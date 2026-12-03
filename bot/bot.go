package bot

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"time"

	"github.com/boyism80/fm/bot/conn"
	"github.com/boyism80/fm/common/config"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	pconst "github.com/boyism80/fm/protocol/constant"
	"github.com/boyism80/fm/protocol/dto"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/stream"
	"github.com/boyism80/fm/types"
)

var ErrConnect = errors.New("connect")

type Outbound interface {
	Opcode() byte
	Serialize(writer *stream.StreamWriter) error
}

type Bot struct {
	Index          int
	ID             string
	Name           string
	Gender         uint8
	CharID         uint32
	Gen            int
	Map            uint32
	FieldKey       uint8
	Ship           uint16 // the ship state the field last showed (response.ShipState*), 0 before it shows one
	Spawn          uint8
	Moved          *types.Point[int16]
	Stance         uint8
	Foothold       int16
	HP             uint16
	MP             uint16
	MaxHP          uint16
	MaxMP          uint16
	Str            uint16
	Dex            uint16
	Int            uint16
	Luk            uint16
	AP             uint16
	SP             uint16
	Level          uint8
	Class          uint16
	EXP            int32
	Meso           int32
	Population     int32
	CP             uint16
	BuddyCapacity  uint8
	NPCs           map[uint32]dto.Npc
	Mobs           map[uint32]dto.Mob
	Controlled     map[uint32]bool
	Others         map[uint32]types.Point[int16]
	Skills         map[uint32]int32
	Drops          map[uint32]Drop
	Reactors       map[uint32]dto.Reactor
	Quests         map[uint16]uint8
	Items          map[constant.InventoryType]map[int16]ItemSlot
	Dialog         constant.DialogType
	NXCash         uint32
	MaplePoint     uint32
	Locker         []*dto.CashShopItem
	Gifts          []*dto.CashShopGift
	SlotLimits     map[constant.InventoryType]uint8
	Stones         map[bool][]uint32
	Macros         []response.SkillMacroEntry
	SecondPassword bool
	buffs          map[constant.BuffFlag]int32
	listed         *dto.Character
	spareCharID    uint32
	cfg            *config.Bot
	conn           *conn.Conn
}

type Relog struct {
	Set         string
	Remove      string
	DeleteSpare bool
	DeleteSelf  bool
	Passwords   []string
}

type RelogResult struct {
	HasSecondPassword bool
	Set               *uint8
	Remove            *uint8
	Deleted           *bool
	DeleteNotice      string
	Rejected          int
	Listed            *dto.Character
}

type ItemSlot struct {
	ItemID      uint32
	Count       uint16
	Speed, Jump int16
	Serial      uint64
	Equip       *dto.Equipment
}

type Drop struct {
	ItemID   uint32
	Meso     int32
	Owner    uint32
	Position types.Point[int16]
}

// NewRunID is the tag of a run that every bot name and account of the run carries: the Unix second in base 36. A
// tag whose names would hold a word the client refuses to send (WZ ForbiddenName, such as "gm") gives way to the
// next second's tag. The words end in at most two digits, so the names of every bot number show in the tag with
// two digits after it.
func NewRunID(resources *wz.Resources) string {
	for t := time.Now().Unix(); ; t++ {
		id := strconv.FormatInt(t, 36)
		valid := true
		for n := 0; n < 100 && valid; n++ {
			valid = resources.ValidName(fmt.Sprintf("b%s%02d", id, n))
		}
		if valid {
			return id
		}
	}
}

func New(cfg *config.Bot, runID string, n int) (*Bot, error) {
	name := fmt.Sprintf("b%s%d", runID, n)
	if len(name) > 12 {
		return nil, fmt.Errorf("character name %q is longer than 12 bytes", name)
	}
	return &Bot{
		Index:      n,
		ID:         fmt.Sprintf("bot_%s_%d", runID, n),
		Name:       name,
		NPCs:       make(map[uint32]dto.Npc),
		Mobs:       make(map[uint32]dto.Mob),
		Controlled: make(map[uint32]bool),
		Others:     make(map[uint32]types.Point[int16]),
		Skills:     make(map[uint32]int32),
		Drops:      make(map[uint32]Drop),
		Reactors:   make(map[uint32]dto.Reactor),
		Quests:     make(map[uint16]uint8),
		Items:      make(map[constant.InventoryType]map[int16]ItemSlot),
		SlotLimits: make(map[constant.InventoryType]uint8),
		Stones:     make(map[bool][]uint32),
		buffs:      make(map[constant.BuffFlag]int32),
		cfg:        cfg,
	}, nil
}

func (b *Bot) Send(pkt Outbound) error {
	if b.conn == nil {
		return fmt.Errorf("bot %s is not connected", b.Name)
	}
	// Like the client, a packet bound to a field carries the key of the field the bot was last sent; a test sets
	// its own key to send a stale one.
	if v := reflect.ValueOf(pkt); v.Kind() == reflect.Pointer && v.Elem().Kind() == reflect.Struct {
		if field, ok := v.Elem().Type().FieldByName("FieldKey"); ok {
			key, err := v.Elem().FieldByIndexErr(field.Index)
			if err == nil && key.CanSet() && key.Kind() == reflect.Uint8 && key.Uint() == 0 {
				key.SetUint(uint64(b.FieldKey))
			}
		}
	}
	if err := b.conn.Send(pkt); err != nil {
		return err
	}
	// The server places the character where the absolute fragments of its last move leave it.
	if move, ok := pkt.(*request.MovePlayer); ok {
		pos, stance, fh := moveEnd(move.Position, b.Stance, b.Foothold, move.Fragments)
		b.Moved, b.Stance, b.Foothold = &pos, stance, fh
	}
	return nil
}

func (b *Bot) SetPongDelay(d time.Duration) {
	b.conn.SetPongDelay(d)
}

func (b *Bot) Close() {
	if b.conn == nil {
		return
	}
	_ = b.conn.Close()
	b.conn = nil
}

func (b *Bot) Listen(onPacket func(gen int, opcode uint16, body []byte), onClose func(gen int, err error)) {
	c, gen := b.conn, b.Gen
	go func() {
		for {
			opcode, body, err := c.Read()
			if err != nil {
				onClose(gen, err)
				return
			}
			onPacket(gen, opcode, body)
		}
	}()
}

func (b *Bot) Update(pkt any) {
	switch p := pkt.(type) {
	case *response.Login:
		b.FieldKey = p.FieldKey
		b.load(p.Character)
	case *response.SetCashShop:
		b.load(p.Character)
	case *response.CashShopBalance:
		b.NXCash, b.MaplePoint = p.NXCash, p.MaplePoint
	case *response.BuddyCapacityUpdate:
		b.BuddyCapacity = p.Capacity
	case *response.SkillMacro:
		b.Macros = p.Entries
	case *response.CashShopResult:
		switch p.Kind {
		case pconst.CashShopResultLocker:
			b.Locker = p.Locker
		case pconst.CashShopResultBought, pconst.CashShopResultPutIn:
			b.Locker = append(b.Locker, p.Item)
			if p.Kind == pconst.CashShopResultPutIn {
				b.removeItem(constant.InventoryType(p.Item.ItemID/1000000), p.Item.ItemID)
			}
		case pconst.CashShopResultTakenOut:
			typ := constant.InventoryType(p.TakenOut.GetItemID() / 1000000)
			b.setItem(typ, p.Slot, p.TakenOut)
			for i, item := range b.Locker {
				if item.ItemID == p.TakenOut.GetItemID() {
					b.Locker = slices.Delete(b.Locker, i, i+1)
					break
				}
			}
		case pconst.CashShopResultPackageBought:
			b.Locker = append(b.Locker, p.Items...)
		case pconst.CashShopResultCouponRedeemed:
			b.Locker = append(b.Locker, p.Items...)
		case pconst.CashShopResultPaidBack, pconst.CashShopResultExpired:
			b.Locker = slices.DeleteFunc(b.Locker, func(item *dto.CashShopItem) bool {
				return item.Serial == p.Serial
			})
		case pconst.CashShopResultGifts:
			b.Gifts = p.Gifts
		case pconst.CashShopResultInventorySlots:
			b.SlotLimits[constant.InventoryType(p.InventoryType)] = uint8(p.Slots)
		}
	case *response.TeleportStoneResult:
		if p.Result == pconst.TeleportStoneResultList {
			b.Stones[p.VIP] = p.Maps
		}
	case *response.ShipState:
		b.Ship = p.State
	case *response.Warp:
		b.FieldKey, b.Ship = p.FieldKey, 0
		if p.Character != nil {
			b.Map, b.Spawn, b.HP = p.Character.Map, p.Character.SpawnPoint, p.Character.Hp
		}
		b.Moved, b.Foothold = nil, 0
		clear(b.NPCs)
		clear(b.Mobs)
		clear(b.Controlled)
		clear(b.Others)
		clear(b.Drops)
		clear(b.Reactors)
	case *response.FieldRelocate:
		b.Spawn, b.Moved, b.Foothold = p.Portal, nil, 0
	case *response.UpdateSelfBuff:
		for _, buff := range p.Buffs {
			b.buffs[buff.Buff] = buff.Value
		}
	case *response.CancelSelfBuff:
		for _, flag := range p.Buffs {
			delete(b.buffs, flag)
		}
	case *response.UpdateStats:
		for stat, value := range p.Stats {
			switch stat {
			case constant.StatHP:
				b.HP = uint16(value)
			case constant.StatMP:
				b.MP = uint16(value)
			case constant.StatMaxHP:
				b.MaxHP = uint16(value)
			case constant.StatMaxMP:
				b.MaxMP = uint16(value)
			case constant.StatStr:
				b.Str = uint16(value)
			case constant.StatDex:
				b.Dex = uint16(value)
			case constant.StatInt:
				b.Int = uint16(value)
			case constant.StatLuk:
				b.Luk = uint16(value)
			case constant.StatAvailableAP:
				b.AP = uint16(value)
			case constant.StatAvailableSP:
				b.SP = uint16(value)
			case constant.StatLevel:
				b.Level = uint8(value)
			case constant.StatClass:
				b.Class = uint16(value)
			case constant.StatEXP:
				b.EXP = value
			case constant.StatMeso:
				b.Meso = value
			case constant.StatPopulation:
				b.Population = value
			}
		}
	case *response.UpdateQuest:
		if p.Status == response.QuestWireStatusNotStarted {
			delete(b.Quests, p.QuestID)
		} else {
			b.Quests[p.QuestID] = p.Status
		}
	case *response.InventoryOperation:
		for _, change := range p.Changes {
			tab := b.Items[change.InventoryType]
			switch change.Mode {
			case response.INVENTORY_MODE_ADD:
				b.setItem(change.InventoryType, change.Slot, change.Item)
			case response.INVENTORY_MODE_UPDATE:
				if slot, ok := tab[change.Slot]; ok {
					slot.Count = change.Count
					tab[change.Slot] = slot
				}
			case response.INVENTORY_MODE_MOVE:
				src, ok := tab[change.Slot]
				if !ok {
					continue
				}
				if dest, ok := tab[change.Dest]; ok {
					tab[change.Slot] = dest
				} else {
					delete(tab, change.Slot)
				}
				tab[change.Dest] = src
			case response.INVENTORY_MODE_REMOVE:
				delete(tab, change.Slot)
			}
		}
	case *response.SpawnNpc:
		b.NPCs[p.NPC.OID] = *p.NPC
	case *response.RemoveNpc:
		delete(b.NPCs, p.OID)
	case *response.SpawnMob:
		b.Mobs[p.Mob.OID] = *p.Mob
	case *response.DieMob:
		delete(b.Mobs, p.OID)
		delete(b.Controlled, p.OID)
	case *response.MoveMob:
		if mob, ok := b.Mobs[p.OID]; ok {
			mob.Position, mob.Stance, mob.Foothold = moveEnd(mob.Position, mob.Stance, mob.Foothold, p.Movements)
			b.Mobs[p.OID] = mob
		}
	case *response.StartControlMob:
		if p.Mob != nil {
			b.Mobs[p.Mob.OID] = *p.Mob
			b.Controlled[p.Mob.OID] = p.Aggro
		}
	case *response.StopControlMob:
		delete(b.Controlled, p.OID)
	case *response.Move:
		pos, _, _ := moveEnd(b.Others[p.Character.ID], 0, 0, p.Fragments)
		b.Others[p.Character.ID] = pos
	case *response.LeavePlayer:
		delete(b.Others, p.ID)
	case *response.UpdateSkills:
		b.Skills[p.SkillID] = p.Level
	case *response.SpawnItem:
		b.Drops[p.ID] = Drop{ItemID: p.ItemModel.GetID(), Owner: p.OwnerID, Position: types.Point[int16]{X: p.Position.X, Y: p.Position.Y}}
	case *response.SpawnMeso:
		b.Drops[p.ID] = Drop{Meso: p.Count, Owner: p.OwnerID, Position: types.Point[int16]{X: p.Position.X, Y: p.Position.Y}}
	case *response.RemoveItem:
		delete(b.Drops, p.OID)
	case *response.SpawnReactor:
		b.Reactors[p.Reactor.OID] = *p.Reactor
	case *response.TriggerReactor:
		if reactor, ok := b.Reactors[p.Reactor.OID]; ok {
			reactor.State = p.Reactor.State
			b.Reactors[p.Reactor.OID] = reactor
		}
	case *response.DestroyReactor:
		delete(b.Reactors, p.Reactor.OID)
	case *response.CarnivalStart:
		b.CP = p.PersonalAvailableCP
	case *response.CarnivalObtainedCP:
		b.CP = p.Avail
	case *response.Dialog:
		b.Dialog = p.Type
	case *response.DialogYesNo:
		b.Dialog = constant.DialogTypeYesNo
	case *response.DialogInput:
		b.Dialog = constant.DialogTypeInput
	case *response.DialogNumber:
		b.Dialog = constant.DialogTypeNumber
	case *response.DialogList:
		b.Dialog = constant.DialogTypeList
	case *response.DialogStyle:
		b.Dialog = constant.DialogTypeStyle
	case *response.DialogAccept:
		b.Dialog = constant.DialogTypeAccept
		if p.EnableEscape {
			b.Dialog = constant.DialogTypeAcceptEscape
		}
	}
}

func (b *Bot) load(character *dto.Character) {
	b.Moved = nil
	clear(b.NPCs)
	clear(b.Mobs)
	clear(b.Controlled)
	clear(b.Others)
	clear(b.Skills)
	clear(b.Drops)
	clear(b.Reactors)
	clear(b.Quests)
	clear(b.Items)
	clear(b.buffs)
	if character == nil {
		return
	}
	b.Map, b.Spawn, b.HP = character.Map, character.SpawnPoint, character.Hp
	b.MP, b.MaxHP, b.MaxMP = character.Mp, character.MaxHp, character.MaxMp
	b.Str, b.Dex, b.Int, b.Luk = character.Str, character.Dex, character.Int, character.Luk
	b.AP, b.SP = character.AbilityPoint, character.SkillPoint
	for _, skill := range character.Skills {
		b.Skills[skill.ID] = int32(skill.SkillLevel)
	}
	b.Level, b.Class, b.EXP, b.Population = character.Level, character.Class, int32(character.Exp), int32(character.Population)
	b.Meso = character.Inventory.Meso
	b.BuddyCapacity = character.BuddyCapacity
	b.Stones[false], b.Stones[true] = character.TeleportStones, character.VipTeleportStones
	for typ, tab := range character.Inventory.Tabs {
		b.SlotLimits[typ] = tab.SlotLimit
		for slot, item := range tab.Items {
			b.setItem(typ, slot, item)
		}
	}
	for parts, item := range character.Inventory.Equipped {
		b.setItem(constant.InventoryTypeEquipment, int16(parts), item)
	}
	for _, q := range character.QuestsStarted {
		b.Quests[q.QuestID] = q.Status
	}
	for _, q := range character.QuestsCompleted {
		b.Quests[q.QuestID] = q.Status
	}
}

// moveEnd is where a move leaves its mover: like the server, only absolute fragments place it.
func moveEnd(pos types.Vector2[int16], stance uint8, fh int16, fragments []dto.MoveFragment) (types.Vector2[int16], uint8, int16) {
	for _, frag := range fragments {
		if move, ok := frag.(*dto.AbsoluteLifeMovement); ok {
			pos, fh = move.Position, move.Foothold
		}
		stance = frag.GetStance()
	}
	return pos, stance, fh
}

func (b *Bot) removeItem(typ constant.InventoryType, itemID uint32) {
	for slot, item := range b.Items[typ] {
		if slot > 0 && item.ItemID == itemID {
			delete(b.Items[typ], slot)
			return
		}
	}
}

func (b *Bot) setItem(typ constant.InventoryType, slot int16, item dto.Item) {
	if item == nil {
		return
	}
	tab, ok := b.Items[typ]
	if !ok {
		tab = make(map[int16]ItemSlot)
		b.Items[typ] = tab
	}
	entry := ItemSlot{ItemID: item.GetItemID(), Count: item.GetCount()}
	switch it := item.(type) {
	case *dto.Equipment:
		entry.Speed, entry.Jump, entry.Equip = int16(it.Speed), int16(it.Jump), it
		if it.UniqueId != nil {
			entry.Serial = *it.UniqueId
		}
	case *dto.CashItem:
		if it.UniqueId != nil {
			entry.Serial = *it.UniqueId
		}
	}
	tab[slot] = entry
}

// MoveStats are the speed and jump the client moves the character with: 100 with the bonus of what it wears and
// of its buffs, within the client's limits.
func (b *Bot) MoveStats() (speed, jump int) {
	speed, jump = 100, 100
	for slot, item := range b.Items[constant.InventoryTypeEquipment] {
		if slot < 0 {
			speed, jump = speed+int(item.Speed), jump+int(item.Jump)
		}
	}
	speed += int(b.buffs[constant.BuffFlagSpeed])
	jump += int(b.buffs[constant.BuffFlagJump])
	return min(max(speed, 80), 140), min(max(jump, 80), 123)
}

// Buff is the value of a buff the server says the bot has.
func (b *Bot) Buff(flag constant.BuffFlag) (int32, bool) {
	v, ok := b.buffs[flag]
	return v, ok
}

func (b *Bot) FindNPC(templateID uint32) (uint32, bool) {
	for oid, npc := range b.NPCs {
		if npc.NpcId == templateID {
			return oid, true
		}
	}
	return 0, false
}

// Move walks the bot to pos the way the client moves; where the map leaves no walk there, it steps straight onto pos.
func (b *Bot) Move(resources *wz.Resources, pos types.Point[int16]) error {
	packets, _, ok := b.Route(resources, pos)
	if !ok {
		from, _ := b.Position(resources)
		packets = []Outbound{&request.MovePlayer{Position: from, Fragments: []dto.MoveFragment{
			&dto.AbsoluteLifeMovement{BasicMovement: &dto.BasicMovement{}, Position: pos},
		}}}
	}
	for _, pkt := range packets {
		if err := b.Send(pkt); err != nil {
			return err
		}
	}
	return nil
}

// Face turns the bot where it stands, as the client does when the player presses the other direction.
func (b *Bot) Face(resources *wz.Resources, left bool) Outbound {
	pos, _ := b.Position(resources)
	stance := uint8(constant.StanceStandingRight)
	if left {
		stance++
	}
	return &request.MovePlayer{Position: pos, Bounds: types.Rect[int16]{Left: pos.X, Top: pos.Y, Right: pos.X, Bottom: pos.Y}, Fragments: []dto.MoveFragment{
		&dto.AbsoluteLifeMovement{BasicMovement: &dto.BasicMovement{Stance: stance}, Position: pos, Foothold: b.Foothold, Duration: 30},
	}}
}

// Route plans the walk to pos and returns the packets the client sends on the way, without sending them.
func (b *Bot) Route(resources *wz.Resources, pos types.Point[int16]) ([]Outbound, types.Point[int16], bool) {
	return b.walk(resources, func(w *walker) bool { return w.moveTo(pos) })
}

// RouteToPortal is Route to a portal of the bot's map, ending where the client takes it.
func (b *Bot) RouteToPortal(resources *wz.Resources, p wz.Portal) ([]Outbound, types.Point[int16], bool) {
	return b.walk(resources, func(w *walker) bool { return w.enter(p) })
}

func (b *Bot) walk(resources *wz.Resources, to func(w *walker) bool) ([]Outbound, types.Point[int16], bool) {
	from, known := b.Position(resources)
	if !known {
		return nil, from, false
	}
	speed, jump := b.MoveStats()
	graph := routeMaps.find(routeKey{mapID: b.Map, speed: speed, jump: jump}, resources.Maps[b.Map])
	graph.mu.Lock()
	defer graph.mu.Unlock()
	w := newWalker(graph, from)
	if !to(w) {
		return nil, from, false
	}
	return w.packets, types.Point[int16]{X: int16(w.x), Y: int16(w.y)}, true
}

// WalkTime is how long the client takes to walk from a point of a map to one of its portals at the base speed and
// jump, or false where the map leaves no walk there.
func WalkTime(resources *wz.Resources, mapID uint32, from types.Point[int16], to wz.Portal) (time.Duration, bool) {
	m := resources.Maps[mapID]
	if m == nil {
		return 0, false
	}
	graph := routeMaps.find(routeKey{mapID: mapID, speed: 100, jump: 100}, m)
	graph.mu.Lock()
	defer graph.mu.Unlock()
	w := newWalker(graph, from)
	if !w.enter(to) {
		return 0, false
	}
	return time.Duration(w.spent) * time.Millisecond, true
}

func (b *Bot) Position(resources *wz.Resources) (types.Point[int16], bool) {
	if b.Moved != nil {
		return *b.Moved, true
	}
	m, ok := resources.Maps[b.Map]
	if !ok {
		return types.Point[int16]{}, false
	}
	portal, ok := m.Portals[b.Spawn]
	if !ok {
		return types.Point[int16]{}, false
	}
	return portal.Position, true
}

func (b *Bot) wait() time.Duration {
	return time.Duration(b.cfg.TimeoutMs) * time.Millisecond
}
