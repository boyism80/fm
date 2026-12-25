package bot

import (
	"cmp"
	"errors"
	"fmt"
	"log"
	"math"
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
	"github.com/boyism80/fm/types"
)

var ErrConnect = errors.New("connect")

type Outbound = conn.Outbound

type Link interface {
	Send(pkt Outbound) error
	Read() (uint16, []byte, error)
	SetDeadline(t time.Time) error
	SetPongDelay(d time.Duration)
	Close() error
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
	Ship           uint16
	Spawn          uint8
	Moved          *types.Point[int16]
	Stance         uint8
	Foothold       int16
	Stood          int16
	Pace           int16
	Sink           int16
	Rising         bool
	routes         *routeMap
	ride           uint32
	rideRoutes     *routeMap
	Saddle         Saddle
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
	MobHP          map[uint32]uint8
	MobBuffs       map[uint32]map[constant.MobBuffFlag]int16
	Controlled     map[uint32]bool
	Others         map[uint32]types.Point[int16]
	Skills         map[uint32]int32
	Masters        map[uint32]int32
	Drops          map[uint32]Drop
	Pet            *dto.ActivePet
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
	cooldowns      map[uint32]time.Time
	listed         *dto.Character
	spareCharID    uint32
	cfg            *config.Bot
	conn           Link
	clock          func() time.Time
	tape           *tape
	playing        *request.MovePlayer
	playFrom       time.Time
	path           *request.MovePlayer
	pathFrom       time.Time
	moves          int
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
	PetSkills   constant.PetSkill
	PetFullness uint8
}

type Drop struct {
	ItemID   uint32
	Meso     int32
	Owner    uint32
	Type     constant.DropType
	Position types.Point[int16]
	Seen     time.Time
}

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
		MobHP:      make(map[uint32]uint8),
		MobBuffs:   make(map[uint32]map[constant.MobBuffFlag]int16),
		Controlled: make(map[uint32]bool),
		Others:     make(map[uint32]types.Point[int16]),
		Skills:     make(map[uint32]int32),
		Masters:    make(map[uint32]int32),
		Drops:      make(map[uint32]Drop),
		Reactors:   make(map[uint32]dto.Reactor),
		Quests:     make(map[uint16]uint8),
		Items:      make(map[constant.InventoryType]map[int16]ItemSlot),
		SlotLimits: make(map[constant.InventoryType]uint8),
		Stones:     make(map[bool][]uint32),
		buffs:      make(map[constant.BuffFlag]int32),
		cooldowns:  make(map[uint32]time.Time),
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
	switch p := pkt.(type) {
	case *request.MovePlayer:
		if err := b.Cut(b.Now()); err != nil {
			return err
		}
		pkt = b.join(p)
	case *request.Warp, *request.UseInnerPortal:
		// The client sends the path up to a portal before the request for it (UserLocal_Update 0x7A3623), so the
		// server checks the portal, or the fall out of the map, where the character is. A request for a fall that went
		// before the path of the fall was turned down, and the bot stood at the bottom of the map for the rest of its run.
		if err := b.Cut(b.Now()); err != nil {
			return err
		}
		if err := b.sendPath(); err != nil {
			return err
		}
	}
	if err := b.conn.Send(pkt); err != nil {
		return err
	}
	if move, ok := pkt.(*request.MovePlayer); ok {
		b.moves++
		b.Place(move)
	}
	return nil
}

func (b *Bot) Moves() int {
	return b.moves
}

func Playable(fragments []dto.MoveFragment) bool {
	for _, frag := range fragments {
		if _, ok := frag.(dto.PathMovement); !ok {
			return false
		}
	}
	return len(fragments) > 0
}

func (b *Bot) Play(move *request.MovePlayer, from time.Time) error {
	if err := b.Cut(b.Now()); err != nil {
		return err
	}
	b.playing, b.playFrom = move, from
	return nil
}

func (b *Bot) Playing() bool {
	return b.playing != nil
}

func (b *Bot) Aloft() bool {
	if b.playing == nil {
		return b.Foothold == 0
	}
	return slices.ContainsFunc(b.playing.Fragments, func(f dto.MoveFragment) bool {
		path, ok := f.(dto.PathMovement)
		return ok && path.Path().Foothold == 0
	})
}

func (b *Bot) Grabs(now time.Time) bool {
	if b.playing == nil {
		return false
	}
	part, _ := playedPart(b.playing, now.Sub(b.playFrom))
	return slices.ContainsFunc(b.playing.Fragments[max(len(part.Fragments)-1, 0):], func(frag dto.MoveFragment) bool {
		f, ok := frag.(*dto.AbsoluteLifeMovement)
		return ok && f.Foothold < 0
	})
}

func (b *Bot) Course(next []Outbound, now, from time.Time, within time.Duration) []dto.AbsoluteLifeMovement {
	var course []dto.AbsoluteLifeMovement
	goes := func() bool {
		n := len(course)
		return time.Duration(n*MoveTick)*time.Millisecond < within || course[n-1].Foothold == 0
	}
	along := func(move *request.MovePlayer, from time.Time) {
		for goes() {
			at := now.Add(time.Duration(len(course)*MoveTick) * time.Millisecond)
			part, whole := playedPart(move, at.Sub(from))
			if whole {
				return
			}
			if n := len(part.Fragments); n > 0 {
				course = append(course, part.Fragments[n-1].(dto.PathMovement).Path())
				continue
			}
			course = append(course, dto.AbsoluteLifeMovement{Position: move.Position, Foothold: b.Foothold})
		}
	}
	if b.playing != nil {
		along(b.playing, b.playFrom)
	}
	for _, pkt := range next {
		move, ok := pkt.(*request.MovePlayer)
		if !ok {
			continue
		}
		blank := slices.IndexFunc(move.Fragments, func(frag dto.MoveFragment) bool {
			_, ok := frag.(dto.PathMovement)
			return !ok
		})
		if blank >= 0 {
			part := *move
			part.Fragments = move.Fragments[:blank]
			along(&part, from)
			return course
		}
		along(move, from)
		for _, frag := range move.Fragments {
			from = from.Add(time.Duration(frag.(dto.PathMovement).Path().Duration) * time.Millisecond)
		}
	}
	return course
}

func (b *Bot) Played(now time.Time) (bool, error) {
	move := b.playing
	if move == nil {
		return true, b.flush(now)
	}
	part, whole := playedPart(move, now.Sub(b.playFrom))
	if !whole {
		if len(part.Fragments) > 0 {
			b.Place(part)
		}
		return false, b.flush(now)
	}
	b.playing = nil
	b.Place(move)
	b.record(move, b.playFrom)
	return true, b.flush(now)
}

func (b *Bot) Cut(now time.Time) error {
	move := b.playing
	if move == nil {
		return nil
	}
	b.playing = nil
	if part, _ := playedPart(move, now.Sub(b.playFrom)); len(part.Fragments) > 0 {
		b.Place(part)
		b.record(part, b.playFrom)
	}
	return b.flush(now)
}

func (b *Bot) record(move *request.MovePlayer, from time.Time) {
	if b.path == nil {
		path := *move
		path.Fragments, path.KeyStates = slices.Clone(move.Fragments), slices.Clone(move.KeyStates)
		b.path, b.pathFrom = &path, from
		return
	}
	b.path.Fragments = append(b.path.Fragments, move.Fragments...)
	b.path.KeyStates = append(b.path.KeyStates, move.KeyStates...)
	b.path.Bounds = types.Rect[int16]{Left: min(b.path.Bounds.Left, move.Bounds.Left), Top: min(b.path.Bounds.Top, move.Bounds.Top), Right: max(b.path.Bounds.Right, move.Bounds.Right), Bottom: max(b.path.Bounds.Bottom, move.Bounds.Bottom)}
}

func (b *Bot) flush(now time.Time) error {
	if now.Sub(b.pathFrom) < moveFlush*time.Millisecond {
		return nil
	}
	return b.sendPath()
}

func (b *Bot) sendPath() error {
	if b.path == nil {
		return nil
	}
	path := b.path
	b.path, path.FieldKey = nil, b.FieldKey
	if b.conn == nil {
		return fmt.Errorf("bot %s is not connected", b.Name)
	}
	b.moves++
	return b.conn.Send(path)
}

func (b *Bot) join(move *request.MovePlayer) *request.MovePlayer {
	if b.path == nil {
		return move
	}
	b.record(move, b.pathFrom)
	path := b.path
	b.path = nil
	path.FieldKey = move.FieldKey
	return path
}

func (b *Bot) Finish() (time.Time, error) {
	move := b.playing
	if move == nil {
		return b.Now(), nil
	}
	b.playing = nil
	end := b.playFrom
	for _, frag := range move.Fragments {
		end = end.Add(time.Duration(frag.(dto.PathMovement).Path().Duration) * time.Millisecond)
	}
	return end, b.Send(move)
}

func playedPart(move *request.MovePlayer, played time.Duration) (*request.MovePlayer, bool) {
	ms := max(int(played/time.Millisecond), 0)
	part := &request.MovePlayer{FieldKey: move.FieldKey, Position: move.Position, Bounds: types.Rect[int16]{Left: move.Position.X, Top: move.Position.Y, Right: move.Position.X, Bottom: move.Position.Y}}
	from, spent := move.Position, 0
	for _, frag := range move.Fragments {
		path := frag.(dto.PathMovement)
		f := path.Path()
		if spent+int(f.Duration) <= ms {
			part.Fragments, spent, from = append(part.Fragments, frag), spent+int(f.Duration), f.Position
			continue
		}
		if left := ms - spent; left > 0 {
			share := float64(left) / float64(f.Duration)
			at, going := types.Vector2[int16]{X: from.X + int16(share*float64(f.Position.X-from.X)), Y: from.Y + int16(share*float64(f.Position.Y-from.Y))}, f.Velocity
			if f.Foothold == 0 {
				x, vx := flown(float64(from.X), float64(f.Position.X), float64(f.Velocity.X), float64(f.Duration)/1000, float64(left)/1000)
				y, vy := flown(float64(from.Y), float64(f.Position.Y), float64(f.Velocity.Y), float64(f.Duration)/1000, float64(left)/1000)
				at, going = types.Vector2[int16]{X: int16(x), Y: int16(y)}, types.Vector2[int16]{X: int16(vx), Y: int16(vy)}
			}
			part.Fragments = append(part.Fragments, path.Upto(int16(left), at, going))
		}
		for _, frag := range part.Fragments {
			p := frag.(dto.PathMovement).Path().Position
			part.Bounds.Left, part.Bounds.Right = min(part.Bounds.Left, p.X), max(part.Bounds.Right, p.X)
			part.Bounds.Top, part.Bounds.Bottom = min(part.Bounds.Top, p.Y), max(part.Bounds.Bottom, p.Y)
		}
		part.KeyStates = move.KeyStates[:min(len(move.KeyStates), (ms+MoveTick-1)/MoveTick)]
		return part, false
	}
	return move, true
}

func flown(p0, p1, v1, span, t float64) (float64, float64) {
	pull := 2 * (v1*span - (p1 - p0)) / (span * span)
	v0 := v1 - pull*span
	return p0 + v0*t + pull*t*t/2, v0 + pull*t
}

func (b *Bot) Place(move *request.MovePlayer) {
	pos, stance, fh := MoveEnd(move.Position, b.Stance, b.Foothold, move.Fragments)
	b.Moved, b.Stance, b.Foothold = &pos, stance, fh
	b.Stood, b.Pace, b.Sink, b.Rising = stoodOn(b.Stood, move.Fragments), paceOf(move.Fragments), sinkOf(move.Fragments), risesOn(move)
}

func (b *Bot) Attach(link Link, clock func() time.Time) {
	b.clock = clock
	b.use(link)
	b.Gen++
}

func (b *Bot) use(link Link) {
	if b.cfg.Load.Record && b.tape == nil {
		t, err := openTape(b.cfg.ReportDir, b.Name, b.Now)
		if err != nil {
			log.Printf("%s tape: %v", b.Name, err)
		}
		b.tape = t
	}
	if b.tape != nil {
		link = tapedLink{Link: link, tape: b.tape}
	}
	b.conn = link
}

func (b *Bot) Now() time.Time {
	if b.clock == nil {
		return time.Now()
	}
	return b.clock()
}

func (b *Bot) SetPongDelay(d time.Duration) {
	b.conn.SetPongDelay(d)
}

func (b *Bot) Channel() int {
	return b.cfg.Channel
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
		b.Moved, b.Foothold, b.Stood, b.playing, b.path = nil, 0, 0, nil, nil
		clear(b.NPCs)
		clear(b.Mobs)
		clear(b.MobHP)
		clear(b.MobBuffs)
		clear(b.Controlled)
		clear(b.Others)
		clear(b.Drops)
		clear(b.Reactors)
	case *response.FieldRelocate:
		b.Spawn, b.Moved, b.Foothold, b.Stood, b.playing, b.path = p.Portal, nil, 0, 0, nil, nil
	case *response.UpdateSelfBuff:
		for _, buff := range p.Buffs {
			b.buffs[buff.Buff] = buff.Value
		}
	case *response.UpdateSelfRidding:
		for _, buff := range p.Buffs {
			b.buffs[buff.Buff] = buff.Value
		}
		b.ride = uint32(p.BuffID)
	case *response.CancelSelfBuff:
		for _, flag := range p.Buffs {
			delete(b.buffs, flag)
		}
		if _, ok := b.buffs[constant.BuffFlagMonsterRiding]; !ok {
			b.ride = 0
		}
	case *response.SkillCooldown:
		if p.RemainingSec == 0 {
			delete(b.cooldowns, p.SkillID)
		} else {
			b.cooldowns[p.SkillID] = b.Now().Add(time.Duration(p.RemainingSec) * time.Second)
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
		delete(b.MobHP, p.Mob.OID)
		b.storeMobBuffs(p.Mob)
	case *response.ShowMobHp:
		if _, ok := b.Mobs[p.OID]; ok {
			b.MobHP[p.OID] = p.Percentage
		}
	case *response.ApplyMobBuff:
		if _, ok := b.Mobs[p.OID]; !ok {
			break
		}
		buffs := b.MobBuffs[p.OID]
		if buffs == nil {
			buffs = make(map[constant.MobBuffFlag]int16)
			b.MobBuffs[p.OID] = buffs
		}
		for flag := constant.MobBuffFlag(1); flag != 0; flag <<= 1 {
			if uint32(p.Status)&uint32(flag) != 0 {
				buffs[flag] = p.X
			}
		}
	case *response.CancelMobBuff:
		for flag := range b.MobBuffs[p.OID] {
			if uint32(p.Status)&uint32(flag) != 0 {
				delete(b.MobBuffs[p.OID], flag)
			}
		}
	case *response.DieMob:
		delete(b.Mobs, p.OID)
		delete(b.MobHP, p.OID)
		delete(b.MobBuffs, p.OID)
		delete(b.Controlled, p.OID)
	case *response.MoveMob:
		if mob, ok := b.Mobs[p.OID]; ok {
			mob.Position, mob.Stance, mob.Foothold = MoveEnd(mob.Position, mob.Stance, mob.Foothold, p.Movements)
			b.Mobs[p.OID] = mob
		}
	case *response.StartControlMob:
		if p.Mob != nil {
			b.Mobs[p.Mob.OID] = *p.Mob
			b.Controlled[p.Mob.OID] = p.Aggro
			b.storeMobBuffs(p.Mob)
		}
	case *response.StopControlMob:
		delete(b.Controlled, p.OID)
	case *response.Move:
		pos, _, _ := MoveEnd(b.Others[p.Character.ID], 0, 0, p.Fragments)
		b.Others[p.Character.ID] = pos
	case *response.LeavePlayer:
		delete(b.Others, p.ID)
	case *response.UpdateSkills:
		b.Skills[p.SkillID] = p.Level
		b.Masters[p.SkillID] = p.MasterLevel
	case *response.SpawnItem:
		b.Drops[p.ID] = Drop{ItemID: p.ItemModel.GetID(), Owner: p.OwnerID, Type: p.DropType, Position: types.Point[int16]{X: p.Position.X, Y: p.Position.Y}, Seen: b.Now()}
	case *response.SpawnMeso:
		b.Drops[p.ID] = Drop{Meso: p.Count, Owner: p.OwnerID, Type: p.DropType, Position: types.Point[int16]{X: p.Position.X, Y: p.Position.Y}, Seen: b.Now()}
	case *response.RemoveItem:
		delete(b.Drops, p.OID)
	case *response.SpawnPet:
		if p.CharacterID == b.CharID {
			b.Pet = p.Pet
		}
	case *response.PetSkillChanged:
		for slot, item := range b.Items[constant.InventoryTypeCash] {
			if item.Serial != p.SN {
				continue
			}
			if p.Add {
				item.PetSkills |= p.Skill
			} else {
				item.PetSkills &^= p.Skill
			}
			b.Items[constant.InventoryTypeCash][slot] = item
		}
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
	b.Moved, b.playing, b.path, b.Pet = nil, nil, nil, nil
	clear(b.NPCs)
	clear(b.Mobs)
	clear(b.MobHP)
	clear(b.MobBuffs)
	clear(b.Controlled)
	clear(b.Others)
	clear(b.Skills)
	clear(b.Drops)
	clear(b.Reactors)
	clear(b.Quests)
	clear(b.Items)
	clear(b.buffs)
	clear(b.cooldowns)
	if character == nil {
		return
	}
	b.Map, b.Spawn, b.HP = character.Map, character.SpawnPoint, character.Hp
	b.MP, b.MaxHP, b.MaxMP = character.Mp, character.MaxHp, character.MaxMp
	b.Str, b.Dex, b.Int, b.Luk = character.Str, character.Dex, character.Int, character.Luk
	b.AP, b.SP = character.AbilityPoint, character.SkillPoint
	for _, skill := range character.Skills {
		b.Skills[skill.ID] = int32(skill.SkillLevel)
		b.Masters[skill.ID] = int32(skill.MasterLevel)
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

func MoveEnd(pos types.Vector2[int16], stance uint8, fh int16, fragments []dto.MoveFragment) (types.Vector2[int16], uint8, int16) {
	for _, frag := range fragments {
		switch move := frag.(type) {
		case *dto.AbsoluteLifeMovement:
			pos, fh = move.Position, move.Foothold
		case *dto.JumpDownMovement:
			pos, fh = move.Position, move.Foothold
		case *dto.TeleportMovement:
			pos, fh = move.Position, move.Foothold
		}
		stance = frag.GetStance()
	}
	return pos, stance, fh
}

func stoodOn(stood int16, fragments []dto.MoveFragment) int16 {
	for _, frag := range fragments {
		var fh int16
		switch move := frag.(type) {
		case *dto.AbsoluteLifeMovement:
			fh = move.Foothold
		case *dto.JumpDownMovement:
			fh = move.Foothold
		case *dto.TeleportMovement:
			fh = move.Foothold
		default:
			continue
		}
		if fh != 0 {
			stood = max(fh, 0)
		}
	}
	return stood
}

func paceOf(fragments []dto.MoveFragment) int16 {
	if len(fragments) > 0 {
		if last, ok := fragments[len(fragments)-1].(dto.PathMovement); ok {
			return last.Path().Velocity.X
		}
	}
	return 0
}

func sinkOf(fragments []dto.MoveFragment) int16 {
	if len(fragments) > 0 {
		if last, ok := fragments[len(fragments)-1].(dto.PathMovement); ok {
			return last.Path().Velocity.Y
		}
	}
	return 0
}

func risesOn(move *request.MovePlayer) bool {
	rises, y := false, move.Position.Y
	for _, frag := range move.Fragments {
		f, ok := frag.(*dto.AbsoluteLifeMovement)
		rises = ok && f.Foothold < 0 && f.Position.Y < y
		if ok {
			y = f.Position.Y
		}
	}
	return rises
}

func (b *Bot) storeMobBuffs(mob *dto.Mob) {
	delete(b.MobBuffs, mob.OID)
	if len(mob.Statuses) == 0 {
		return
	}
	buffs := make(map[constant.MobBuffFlag]int16, len(mob.Statuses))
	i := 0
	for flag := constant.MobBuffFlag(1); flag != 0 && i < len(mob.Statuses); flag <<= 1 {
		if uint32(mob.StatusMask)&uint32(flag) != 0 {
			buffs[flag] = mob.Statuses[i].X
			i++
		}
	}
	b.MobBuffs[mob.OID] = buffs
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
	case *dto.PetItem:
		entry.PetSkills, entry.PetFullness = constant.PetSkill(it.PetFlags), it.PetFullness
		if it.UniqueId != nil {
			entry.Serial = *it.UniqueId
		}
	}
	tab[slot] = entry
}

func (b *Bot) MoveStats() (speed, jump int) {
	speed, jump = b.gearMove()
	return moveLimits(speed+int(b.buffs[constant.BuffFlagSpeed]), jump+int(b.buffs[constant.BuffFlagJump]))
}

func (b *Bot) gearMove() (speed, jump int) {
	speed, jump = 100, 100
	for slot, item := range b.Items[constant.InventoryTypeEquipment] {
		if slot < 0 {
			speed, jump = speed+int(item.Speed), jump+int(item.Jump)
		}
	}
	return speed, jump
}

func moveLimits(speed, jump int) (int, int) {
	return min(max(speed, 80), 140), min(max(jump, 80), 123)
}

func (b *Bot) Ride() uint32 {
	return b.ride
}

func (b *Bot) aboard(resources *wz.Resources, vehicle uint32) *routeMap {
	item, ok := resources.Items[vehicle].(wz.Equipment)
	if !ok {
		return nil
	}
	mob := resources.TamingMobs[item.GetTamingMob()]
	if mob == nil {
		return nil
	}
	key := b.route(resources)
	key.rideSpeed, key.rideJump = mob.Speed, mob.Jump
	return b.hold(resources, &b.rideRoutes, key)
}

func (b *Bot) route(resources *wz.Resources) routeKey {
	speed, jump := b.MoveStats()
	return b.routeOn(resources, b.Map, speed, jump, int(b.MP))
}

func (b *Bot) forecastRoute(resources *wz.Resources, id uint32) routeKey {
	speed, jump := moveLimits(b.gearMove())
	return b.routeOn(resources, id, speed, jump, int(b.MaxMP))
}

func (b *Bot) routeOn(resources *wz.Resources, id uint32, speed, jump, mp int) routeKey {
	key := routeKey{mapID: id, speed: speed, jump: jump}
	for _, skill := range []constant.SkillID{constant.SkillFlashJump, constant.SkillFlashJumpCygnus} {
		if level := b.Skills[uint32(skill)]; level > 0 {
			key.flash, key.flashLevel = uint32(skill), int(level)
		}
	}
	for _, skill := range []constant.SkillID{constant.SkillTeleport, constant.SkillTeleport2201002, constant.SkillTeleport2301001, constant.SkillTeleportCygnus} {
		level := b.Skills[uint32(skill)]
		if sk := resources.Skills[uint32(skill)]; level > 0 && sk != nil && sk.LevelData[int(level)] != nil && sk.LevelData[int(level)].MPCon <= mp {
			key.teleport, key.teleportLevel, key.teleportRange = uint32(skill), int(level), int(sk.LevelData[int(level)].Range)
		}
	}
	return key
}

func (b *Bot) graph(resources *wz.Resources) *routeMap {
	if b.ride != 0 {
		if g := b.aboard(resources, uint32(b.buffs[constant.BuffFlagMonsterRiding])); g != nil {
			return g
		}
	}
	return b.hold(resources, &b.routes, b.route(resources))
}

func (b *Bot) hold(resources *wz.Resources, routes **routeMap, key routeKey) *routeMap {
	if *routes == nil || (*routes).key != key {
		*routes = routeMaps.find(key, resources.Maps[b.Map])
	}
	return *routes
}

func (b *Bot) Buff(flag constant.BuffFlag) (int32, bool) {
	v, ok := b.buffs[flag]
	return v, ok
}

func (b *Bot) Sick(flag constant.DebuffFlag) bool {
	_, ok := b.buffs[constant.BuffFlag{Mask: flag.Mask, Position: flag.Position}]
	return ok
}

func (b *Bot) Cooling(skill uint32, now time.Time) bool {
	return now.Before(b.cooldowns[skill])
}

func (b *Bot) FindNPC(templateID uint32) (uint32, bool) {
	for oid, npc := range b.NPCs {
		if npc.NpcId == templateID {
			return oid, true
		}
	}
	return 0, false
}

func (b *Bot) Move(resources *wz.Resources, pos types.Point[int16]) error {
	packets, _, ok := b.Route(resources, pos, Strike{}, nil, nil)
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

func (b *Bot) Face(resources *wz.Resources, left bool) *request.MovePlayer {
	pos, _ := b.Position(resources)
	stance := uint8(constant.StanceStandingRight)
	if left {
		stance++
	}
	return &request.MovePlayer{Position: pos, Bounds: types.Rect[int16]{Left: pos.X, Top: pos.Y, Right: pos.X, Bottom: pos.Y}, Fragments: []dto.MoveFragment{
		&dto.AbsoluteLifeMovement{BasicMovement: &dto.BasicMovement{Stance: stance}, Position: pos, Velocity: types.Vector2[int16]{X: b.Pace}, Foothold: b.Foothold, Duration: 30},
	}}
}

func (b *Bot) Route(resources *wz.Resources, pos types.Point[int16], last Strike, strike Striker, fire Fire) ([]Outbound, types.Point[int16], bool) {
	return b.walk(resources, func(w *walker) bool {
		w.strike, w.fire = strike, fire
		w.act(last)
		return w.moveTo(pos)
	})
}

type Way struct {
	Time, Hits time.Duration
	Exposed    bool
	g          *routeMap
	label      *routeLabel
	water      *waterSearch
	cell       int
	swimmer    *walker
	end        types.Point[int16]
	fire       Fire
	spent      float64
}

func (w Way) Arrival() time.Duration {
	if w.water == nil {
		return w.Time
	}
	swim := *w.swimmer
	if !swim.moveTo(w.end) {
		return w.Time
	}
	return time.Duration(swim.spent) * time.Millisecond
}

func (w Way) Toll(bodies Bodies) Toll {
	var toll Toll
	if w.fire == nil || w.label == nil && w.water == nil {
		return toll
	}
	g := w.g
	_, speed := g.walkPower()
	ms := exposeStep / speed * 1000
	type touch struct {
		Touch
		at    types.Point[int16]
		after float64
	}
	var touches []touch
	pass := func(at types.Point[int16], there, ms float64) {
		shots := w.fire(at, there)
		toll.HP, toll.MP = toll.HP+shots.HP*ms, toll.MP+shots.MP*ms
		if t, ok := bodies.Touch(at, there); ok {
			touches = append(touches, touch{Touch: t, at: at, after: there})
		}
	}
	walk := func(n int, x1, x2, after float64) {
		chain := g.nodes[n].chain
		if chain < 0 {
			return
		}
		lo, hi := min(x1, x2), max(x1, x2)
		for x := math.Floor(lo/exposeStep) * exposeStep; x <= hi; x += exposeStep {
			y, ok := g.surface(chain, x)
			if !ok || x < lo {
				continue
			}
			pass(types.Point[int16]{X: int16(x), Y: int16(y)}, after+math.Abs(x-x1)/exposeStep*ms, ms)
		}
	}
	if w.water != nil {
		for at := w.cell; at != w.water.start; at = w.water.prev[at] {
			x, y := w.water.center(at)
			pass(types.Point[int16]{X: int16(x), Y: int16(y)}, w.spent+w.water.time[at], w.water.time[at]-w.water.time[w.water.prev[at]])
		}
	} else {
		walk(w.label.node, w.label.at, float64(w.end.X), w.spent+w.label.cost)
	}
	for l := w.label; l != nil && l.prev != nil; l = l.prev {
		from, p := l.at, l.prev
		if l.act != nil {
			from = l.act.act.x
		}
		walk(p.node, p.at, from, w.spent+p.cost)
		if node := g.nodes[l.node]; node.chain < 0 && (g.nodes[p.node].chain >= 0 || g.nodes[p.node].rope.ID != node.rope.ID) {
			shots := w.fire(types.Point[int16]{X: node.rope.X, Y: int16(l.at)}, w.spent+l.cost)
			if shots.Rate > 0 {
				toll.HP, toll.MP = toll.HP+shots.Aloft*shots.HP/shots.Rate, toll.MP+shots.Aloft*shots.MP/shots.Rate
			}
		}
	}
	slices.SortFunc(touches, func(p, q touch) int { return cmp.Compare(p.after, q.after) })
	safe := bodies.Safe
	for _, t := range touches {
		if t.after >= safe {
			thrown := g.fall(t.at).side(t.Left)
			toll.HP, toll.MP, safe = toll.HP+t.HP, toll.MP+t.MP, t.after+bodies.Every
			toll.Thrown += time.Duration(t.Throws * (thrown.flight + thrown.loss) * float64(time.Millisecond))
		}
	}
	return toll
}

func (b *Bot) Travel(resources *wz.Resources, fire Fire) (func(pos types.Point[int16]) (Way, bool), bool) {
	from, known := b.Position(resources)
	if !known {
		return nil, false
	}
	return b.travels(resources, b.walker(b.graph(resources), from), fire)
}

func (b *Bot) travels(resources *wz.Resources, w *walker, fire Fire) (func(pos types.Point[int16]) (Way, bool), bool) {
	b.saddle(resources, w)
	w.fire = fire
	return w.g.travel(w)
}

func (b *Bot) TravelFrom(resources *wz.Resources, from types.Point[int16], fire Fire) (func(pos types.Point[int16]) (Way, bool), bool) {
	return b.travels(resources, walkerAt(b.graph(resources), from), fire)
}

func (b *Bot) Walks(resources *wz.Resources, id uint32, points []types.Point[int16]) func(from, to types.Point[int16]) (time.Duration, bool) {
	key := b.forecastRoute(resources, id)
	rows := make(map[types.Point[int16]]map[types.Point[int16]]travelTime)
	row := func(from types.Point[int16]) map[types.Point[int16]]travelTime {
		travels.mu.Lock()
		walks, ok := travels.rows[rowKey{route: key, from: from}]
		travels.mu.Unlock()
		if ok && len(walks) >= len(points) {
			return walks
		}
		walks = make(map[types.Point[int16]]travelTime, len(points))
		graph := routeMaps.find(key, resources.Maps[id])
		walk := graph.walks(from)
		for _, to := range points {
			var t travelTime
			if at, ok := graph.under(to); ok {
				t.time, t.ok = walk(at)
			}
			walks[to] = t
		}
		travels.mu.Lock()
		travels.rows[rowKey{route: key, from: from}] = walks
		travels.mu.Unlock()
		return walks
	}
	return func(from, to types.Point[int16]) (time.Duration, bool) {
		walks, ok := rows[from]
		if !ok {
			walks = row(from)
			rows[from] = walks
		}
		t := walks[to]
		return t.time, t.ok
	}
}

func (g *routeMap) walks(from types.Point[int16]) func(to types.Point[int16]) (time.Duration, bool) {
	start, ok := g.under(from)
	if !ok {
		return func(types.Point[int16]) (time.Duration, bool) { return 0, false }
	}
	if g.swim && g.tree != nil {
		way := walkerAt(g, start).swims()
		return func(to types.Point[int16]) (time.Duration, bool) {
			w, ok := way(to)
			return w.Time, ok && !w.Exposed
		}
	}
	var labels routeLabels
	if w := walkerAt(g, start); w.node() >= 0 {
		labels = w.reach()
	}
	return func(to types.Point[int16]) (time.Duration, bool) { return g.walkTime(labels, to) }
}

func (g *routeMap) under(p types.Point[int16]) (types.Point[int16], bool) {
	_, top, ok := g.below(float64(p.X), float64(p.Y)-portalLift, 0)
	if !ok {
		return types.Point[int16]{}, false
	}
	return types.Point[int16]{X: p.X, Y: int16(top)}, true
}

func (g *routeMap) travel(w *walker) (func(pos types.Point[int16]) (Way, bool), bool) {
	var reckon func(pos types.Point[int16]) (Way, bool)
	switch {
	case g.swim && g.tree != nil:
		reckon = w.swims()
	case w.node() < 0:
		return nil, false
	default:
		labels := w.reach()
		reckon = func(pos types.Point[int16]) (Way, bool) { return g.way(labels, pos) }
	}
	return func(pos types.Point[int16]) (Way, bool) {
		way, ok := reckon(pos)
		way.fire, way.spent = w.fire, float64(w.spent)
		return way, ok
	}, true
}

func (w *walker) reach() routeLabels {
	labels, _ := w.search(func(int, float64) float64 { return 0 }, func(int) bool { return false })
	return labels
}

func (g *routeMap) walkTime(labels routeLabels, pos types.Point[int16]) (time.Duration, bool) {
	way, ok := g.way(labels, pos)
	return way.Time, ok && !way.Exposed
}

func (g *routeMap) way(labels routeLabels, pos types.Point[int16]) (Way, bool) {
	n, y, ok := g.goal(float64(pos.X), float64(pos.Y), portalReachY)
	l := labels.at(n)
	if !ok || l == nil {
		return Way{}, false
	}
	if !l.riding && g.foot != nil {
		g = g.foot
	}
	rest := g.floorTime(math.Abs(float64(pos.X) - l.at))
	if g.nodes[n].chain < 0 {
		rest = math.Abs(y-l.at) / climbRate * 1000
	}
	return Way{
		Time:    time.Duration((l.cost + rest) * float64(time.Millisecond)),
		Hits:    time.Duration(l.hits * float64(time.Millisecond)),
		Exposed: l.exposed,
		g:       g,
		label:   l,
		end:     pos,
	}, true
}

func (b *Bot) RouteToPortal(resources *wz.Resources, p wz.Portal, last Strike, strike Striker, fire Fire) ([]Outbound, types.Point[int16], bool) {
	return b.walk(resources, func(w *walker) bool {
		w.strike, w.fire = strike, fire
		w.act(last)
		return w.enter(p)
	})
}

func (b *Bot) JumpTop(resources *wz.Resources) (height int16, rise time.Duration) {
	g := b.graph(resources)
	if g.swim {
		return 0, 0
	}
	speed := jumpSpeed * g.jump
	return int16(speed * speed / (2 * gravityAcc)), time.Duration(speed / gravityAcc * float64(time.Second))
}

func (b *Bot) Leap(resources *wz.Resources, dir int, turn bool, last Strike, strike Striker) ([]Outbound, types.Point[int16], bool) {
	return b.walk(resources, func(w *walker) bool {
		w.act(last)
		if w.fh == 0 || !w.step(dir, 0, true) {
			return false
		}
		hold := dir
		if turn {
			back := -dir
			if dir == 0 && w.left {
				back = 1
			} else if dir == 0 {
				back = -1
			}
			if !w.step(back, 0, false) {
				return false
			}
			hold = 0
		}
		w.strike = strike
		for w.fh == 0 && w.rope == 0 {
			if !w.step(hold, 0, false) {
				return false
			}
		}
		w.strike = nil
		return w.settle()
	})
}

func (b *Bot) Teleport(resources *wz.Resources, dir int) ([]Outbound, types.Point[int16], bool) {
	return b.walk(resources, func(w *walker) bool { return w.teleport(dir, 0) })
}

func (b *Bot) Land(resources *wz.Resources) ([]Outbound, types.Point[int16], bool) {
	return b.walk(resources, func(w *walker) bool {
		if w.fh != 0 || w.rope != 0 {
			return true
		}
		return w.settle() || w.exited != nil
	})
}

func (b *Bot) Halt(resources *wz.Resources) ([]Outbound, types.Point[int16], bool) {
	return b.walk(resources, func(w *walker) bool {
		if w.rope != 0 {
			return true
		}
		return w.settle()
	})
}

func (b *Bot) Knock(resources *wz.Resources, vx, vy float64, last Strike, strike Striker) ([]Outbound, types.Point[int16], bool) {
	return b.walk(resources, func(w *walker) bool {
		w.act(last)
		w.knock(vx, vy)
		w.strike = strike
		landed := w.land()
		w.strike = nil
		return landed && w.settle() || w.exited != nil
	})
}

func (b *Bot) Slide(resources *wz.Resources, last Strike) ([]Outbound, types.Point[int16], bool) {
	return b.walk(resources, func(w *walker) bool {
		w.act(last)
		for len(w.slide) > 0 {
			if !w.tick(0, 0, false) {
				return false
			}
		}
		return w.settle() || w.exited != nil
	})
}

type Footing int

const (
	InAir Footing = iota
	OnFloor
	OnRope
	ClimbingUp
)

type Dodge struct {
	Packets []Outbound
	End     types.Point[int16]
	At      types.Point[int16]
	After   int
	Struck  bool
	Kept    bool
}

func (d Dodge) Beats(o Dodge) bool {
	switch {
	case d.Kept != o.Kept:
		return d.Kept
	case d.End.Y != o.End.Y:
		return d.End.Y < o.End.Y
	}
	return !d.Struck && o.Struck
}

func (b *Bot) Dodge(resources *wz.Resources, wait, horizon, dir, x, y int, hit func(at types.Point[int16], on Footing, after int) (float64, float64, bool)) (Dodge, bool) {
	var d Dodge
	if dir == 0 {
		x, y = 0, 0
	}
	var lost *walker
	packets, end, ok := b.walk(resources, func(w *walker) bool {
		lost = w
		start, on := w.ground()
		if !on {
			return false
		}
		t := 0
		tick := func(jump int) bool {
			kx, ky := 0, 0
			if w.fh == 0 && w.rope == 0 {
				kx, ky = x, y
			}
			if jump != 0 {
				kx, ky = jump, 0
			}
			if !w.step(kx, ky, jump != 0) {
				return false
			}
			t += MoveTick
			if d.Struck {
				return true
			}
			at := types.Point[int16]{X: int16(w.x), Y: int16(w.y)}
			if vx, vy, found := hit(at, w.footing(), t); found {
				d.Struck, d.At, d.After = true, at, t
				w.knock(vx, vy)
			}
			return true
		}
		for t < wait {
			if !tick(0) {
				return false
			}
		}
		if dir != 0 && (w.fh != 0 || w.rope != 0) && !tick(dir) {
			return false
		}
		for t < horizon || w.fh == 0 && w.rope == 0 {
			if !tick(0) {
				return false
			}
		}
		if !w.settle() {
			return false
		}
		end, on := w.ground()
		d.Kept = on && end == start
		return true
	})
	if !ok && d.Struck && lost != nil && lost.out() {
		return Dodge{End: types.Point[int16]{X: int16(lost.x), Y: math.MaxInt16}, At: d.At, After: d.After, Struck: true}, true
	}
	d.Packets, d.End = packets, end
	return d, ok
}

func (b *Bot) Keeps(resources *wz.Resources, vx, vy float64) bool {
	from, known := b.Position(resources)
	return known && b.keeps(resources, func(g *routeMap) *walker { return b.walker(g, from) }, vx, vy)
}

func (b *Bot) KeepsAt(resources *wz.Resources, from types.Point[int16], vx, vy float64) bool {
	return b.keeps(resources, func(g *routeMap) *walker { return walkerAt(g, from) }, vx, vy)
}

func (b *Bot) Fall(resources *wz.Resources, at types.Point[int16], left bool) (back, flight time.Duration, ok bool) {
	graph := b.graph(resources)
	return graph.fall(at).side(left).durations()
}

func (b *Bot) Falls(resources *wz.Resources, id uint32, stands []types.Point[int16]) func(at types.Point[int16], left bool) (back, flight time.Duration, ok bool) {
	key := b.forecastRoute(resources, id)
	falls := make(map[types.Point[int16]]knockSides, len(stands))
	return func(at types.Point[int16], left bool) (time.Duration, time.Duration, bool) {
		c, ok := falls[at]
		if !ok {
			travels.mu.Lock()
			c, ok = travels.falls[fallKey{route: key, at: at}]
			travels.mu.Unlock()
		}
		if !ok {
			graph := routeMaps.find(key, resources.Maps[id])
			c = graph.fall(at)
			travels.mu.Lock()
			travels.falls[fallKey{route: key, at: at}] = c
			travels.mu.Unlock()
		}
		falls[at] = c
		return c.side(left).durations()
	}
}

func (b *Bot) Exposed(resources *wz.Resources, move *request.MovePlayer, fire Fire) bool {
	graph := b.graph(resources)
	w := &walker{g: graph, fire: fire}
	from, on := move.Position, b.Foothold
	for _, frag := range move.Fragments {
		f, ok := frag.(*dto.AbsoluteLifeMovement)
		if !ok {
			on = 0
			continue
		}
		to := types.Point[int16]{X: f.Position.X, Y: f.Position.Y}
		switch {
		case f.Foothold > 0 && on > 0 && graph.chainOf[on] == graph.chainOf[f.Foothold]:
			if c := w.exposure(graph.chainOf[f.Foothold], float64(from.X), float64(to.X), 0); c.lost || c.loss > 0 {
				return true
			}
		case f.Foothold < 0 && f.Foothold != on:
			if c := w.grabExposure(graph.findRopeByID(-f.Foothold).X, float64(to.Y), 0); c.lost || c.loss > 0 {
				return true
			}
		}
		from, on = to, f.Foothold
	}
	return false
}

func (b *Bot) keeps(resources *wz.Resources, place func(g *routeMap) *walker, vx, vy float64) bool {
	kept := false
	_, _, ok := b.walkFrom(resources, place, func(w *walker) bool {
		kept = w.holds(vx, vy)
		return true
	})
	return ok && kept
}

func (b *Bot) walk(resources *wz.Resources, to func(w *walker) bool) ([]Outbound, types.Point[int16], bool) {
	from, known := b.Position(resources)
	if !known {
		return nil, from, false
	}
	return b.walkFrom(resources, func(g *routeMap) *walker { return b.walker(g, from) }, to)
}

func (b *Bot) walker(g *routeMap, from types.Point[int16]) *walker {
	if b.Moved == nil {
		return walkerAt(g, from)
	}
	w := newWalker(g, from, b.Foothold, b.Stood)
	if b.Foothold == 0 {
		w.vx, w.vy = float64(b.Pace), float64(b.Sink)
	}
	if fh, ok := g.footholds[w.fh]; ok && w.fh != 0 {
		w.speed = float64(b.Pace) * math.Hypot(float64(fh.X2-fh.X1), float64(fh.Y2-fh.Y1)) / float64(fh.X2-fh.X1)
		w.stand(fh)
	}
	return w
}

func (b *Bot) saddle(resources *wz.Resources, w *walker) {
	w.saddle, w.mount = b.Saddle, nil
	w.turning, w.rest = int(b.Saddle.Answered/time.Millisecond), int(b.Saddle.Free/time.Millisecond)
	if b.Saddle.Vehicle != 0 {
		w.mount = b.aboard(resources, b.Saddle.Vehicle)
	}
}

func (b *Bot) walkFrom(resources *wz.Resources, place func(g *routeMap) *walker, to func(w *walker) bool) ([]Outbound, types.Point[int16], bool) {
	graph := b.graph(resources)
	w := place(graph)
	b.saddle(resources, w)
	if !to(w) {
		return nil, w.start, false
	}
	return w.packets, types.Point[int16]{X: int16(w.x), Y: int16(w.y)}, true
}

func WalkTime(resources *wz.Resources, mapID uint32, from types.Point[int16], to wz.Portal) (time.Duration, bool) {
	return walkTime(resources, mapID, from, func(w *walker) bool { return w.enter(to) })
}

func WalkTimeTo(resources *wz.Resources, mapID uint32, from, to types.Point[int16]) (time.Duration, bool) {
	return walkTime(resources, mapID, from, func(w *walker) bool { return w.moveTo(to) })
}

func walkTime(resources *wz.Resources, mapID uint32, from types.Point[int16], reach func(w *walker) bool) (time.Duration, bool) {
	m := resources.Maps[mapID]
	if m == nil {
		return 0, false
	}
	graph := routeMaps.find(routeKey{mapID: mapID, speed: 100, jump: 100}, m)
	w := walkerAt(graph, from)
	if !reach(w) {
		return 0, false
	}
	return time.Duration(w.spent) * time.Millisecond, true
}

func (b *Bot) OnRope() bool {
	return b.Foothold < 0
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
