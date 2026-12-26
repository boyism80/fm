package game

import (
	"fmt"
	"log"
	"sync/atomic"
	"time"

	"github.com/asynkron/protoactor-go/actor"
	"github.com/boyism80/fm/core/clock"

	"github.com/boyism80/fm/core/luax"
	"github.com/boyism80/fm/maple/constant"
	pconst "github.com/boyism80/fm/protocol/constant"
	"github.com/boyism80/fm/protocol/dto"
	internal "github.com/boyism80/fm/protocol/protobuf/gengo/fminternal"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/stream"
	"github.com/boyism80/fm/types"
	lua "github.com/yuin/gopher-lua"
)

const (
	spawnBalloonItemID        = 5110000
	spawnBalloonMax    uint16 = 250
)

type Look struct {
	gender    uint8
	skinColor uint8
	face      uint32
	hair      uint32
}

type sendable = Sendable

type Character struct {
	lifeCore
	sendable

	id               uint32
	name             string
	look             Look
	level            uint8
	exp              uint32
	expReachedAt     time.Time
	stats            *Stats
	scene            *Scene
	points           *Points
	mega             bool
	random           [3]stream.RandomStream
	quests           *Quests
	wedding          *Wedding
	cashWishlist     []uint32
	teleportStones   *TeleportStones
	monsterBook      *MonsterBook
	dialog           *Dialog
	listener         CharacterListener
	class            constant.ClassType
	role             constant.CharacterRole
	accountID        uint32
	chatBlockedUntil time.Time
	account          *Account
	inventory        *Inventory
	escrow           *Escrow
	duey             *Duey
	unsettled        *UnsettledRequests
	storeBank        *StoreBank
	miniRoom         MiniRoom
	remoteShops      *RemoteShops
	skills           *Skills
	keyLayout        *KeyLayout
	itemEffectID     uint32
	chalkboard       string
	chair            uint32
	berserk          bool
	fieldTeam        constant.CarnivalTeam
	fieldKey         uint8
	nextConsumeAt    time.Time
	nextCatchAt      time.Time
	lastHeal         lastHeal
	buffs            *Buffs
	cheat            *CheatTracker
	debuffs          *Debuffs
	summons          *Summons
	pets             *Pets
	mount            *Mount
	doors            *Doors
	party            *PartyMembership
	guild            *GuildMembership
	buddies          *BuddyList
	family           *Family
	messenger        *Messenger
	notes            *Notes
	gm               GMMode
	stateMachine     *StateMachine
	carnival         *CarnivalMembership
	dojo             *Dojo
	lieDetector      *LieDetector
	savedLocations   *SavedLocations
	records          *Records
	session          session
}

type session struct {
	loggedOut     atomic.Bool
	logoutEntry   chan *internal.CharacterSaveEntry
	destination   atomic.Pointer[Map]
	cashItemInUse atomic.Bool
}

func (ch *Character) Destination() *Map {
	return ch.session.destination.Load()
}

func (ch *Character) BeginMove(target *Map) bool {
	return ch.session.destination.CompareAndSwap(nil, target)
}

func (ch *Character) FinishMove(target *Map) {
	ch.session.destination.CompareAndSwap(target, nil)
}

func (ch *Character) GetObjectType() constant.ObjectType {
	return constant.ObjectTypeCharacter
}

func (ch *Character) Is(typ constant.ObjectType) bool {
	return ch.GetObjectType().Has(typ)
}

func (ch *Character) team() constant.CarnivalTeam {
	if team := ch.carnival.Team(); team != nil {
		return team.teamID
	}
	return ch.fieldTeam
}

// WearFieldCostume dresses the character in the clothes of the map on its own screen. The others see them by its spawn.
func (ch *Character) WearFieldCostume(team constant.CarnivalTeam) {
	if ch.GetMap() == nil {
		return
	}
	ch.listener.OnFieldCostume(ch, team)
}

func (ch *Character) SendSpawnSyncToViewer(viewer *Character) {
	if ch == nil || viewer == nil {
		return
	}
	if ch.GetID() == viewer.GetID() {
		return
	}
	if ch.IsHidden() && !viewer.HasRoleAtLeast(ch.role) {
		return
	}
	spawnBuffData := ch.buffs.SpawnPlayerData()
	diseaseReasons, poisonDamage := ch.debuffs.SpawnReasons()
	spawnPacket := &response.SpawnPlayer{
		Character:         ch.BuildS2C(),
		BuffStates:        spawnBuffData.BuffStates,
		Diseases:          ch.debuffs.DiseaseMask(),
		DiseaseReasons:    diseaseReasons,
		PoisonDamage:      poisonDamage,
		Balloons:          uint32(min(ch.inventory.GetCountByItemID(spawnBalloonItemID), spawnBalloonMax)),
		SpeedBuff:         spawnBuffData.SpeedBuff,
		ComboCount:        spawnBuffData.ComboCount,
		WKChargeSkillId:   spawnBuffData.WKChargeSkillID,
		MorphId:           spawnBuffData.MorphID,
		SpiritClawSkillId: spawnBuffData.SpiritClawSkillID,
		ItemEffectId:      ch.itemEffectID,
		ChairId:           ch.chair,
		Chalkboard:        ch.chalkboard,
		MountLevel:        ch.mount.level,
		MountExp:          ch.mount.exp,
		MountFatigue:      ch.mount.fatigue,
		CrushRing:         ch.inventory.WornRing(ch.inventory.rings.left),
		FriendshipRing:    ch.inventory.WornRing(ch.inventory.rings.mid),
		MarriageRing:      ch.wedding.BuildRingS2C(),
		HasTeam:           ch.GetMap() != nil && ch.GetMap().wz.HasTeam(),
		Team:              ch.team(),
	}
	switch room := ch.miniRoom.(type) {
	case *PersonalShop:
		if room.published && room.owner == ch {
			balloon := room.balloon()
			spawnPacket.MiniRoomBalloon = &balloon
		}
	case *MiniGame:
		if room.owner == ch {
			balloon := room.balloon()
			spawnPacket.MiniRoomBalloon = &balloon
		}
	}
	if ch.pets.active != nil {
		spawnPacket.Pet = ch.pets.active.BuildS2C()
	}
	if guildID, ok := ch.guild.ID(); ok && ch.gameWorld != nil {
		if guild := ch.gameWorld.Systems().Get[*GuildSystem]().Get(guildID); guild != nil {
			spawnPacket.GuildName = guild.name
			if guild.logo != nil {
				spawnPacket.GuildLogoBG = uint16(guild.logo.logoBG)
				spawnPacket.GuildLogoBGColor = uint8(guild.logo.logoBGColor)
				spawnPacket.GuildLogo = uint16(guild.logo.logo)
				spawnPacket.GuildLogoColor = uint8(guild.logo.logoColor)
			}
		}
	}
	viewer.Send(spawnPacket, types.SEND_POLICY_ENCRYPT)

	// SpawnPlayer does not carry these buffs; send the same remote packets as OnBuffAdded.
	seen := map[Buff]struct{}{}
	for _, flag := range []constant.BuffFlag{
		constant.BuffFlagMonsterRiding,
		constant.BuffFlagEnergyCharge,
		constant.BuffFlagDashSpeed,
		constant.BuffFlagBarrier,
	} {
		entity := ch.buffs.GetEntity(flag)
		if entity == nil {
			continue
		}
		if _, ok := seen[entity]; ok {
			continue
		}
		seen[entity] = struct{}{}
		values := entity.GetValues()
		if len(values) == 0 {
			continue
		}
		viewer.Send(RemoteBuffPacket(ch.GetID(), entity.GetBuffID(), entity.RemainingDuration(clock.Now()), values), types.SEND_POLICY_ENCRYPT)
	}

	if ch.berserk {
		flag := uint8(1)
		viewer.Send(&response.ShowSkillEffect{
			CharacterID: ch.GetID(),
			Type:        pconst.SkillEffectTypeCast,
			SkillID:     uint32(constant.SkillBerserk),
			SkillLevel:  uint8(ch.skills.Level(uint32(constant.SkillBerserk))),
			Additional:  &flag,
		}, types.SEND_POLICY_ENCRYPT)
	}
}

func (ch *Character) SendDestroySyncToViewer(viewer *Character) {
	if ch == nil || viewer == nil {
		return
	}
	if ch.GetID() == viewer.GetID() {
		return
	}
	if ch.IsHidden() && !viewer.HasRoleAtLeast(ch.role) {
		return
	}
	viewer.Send(&response.LeavePlayer{ID: ch.GetID()}, types.SEND_POLICY_ENCRYPT)
}

func (ch *Character) GetBonusHp() int32   { return ch.bonusHp }
func (ch *Character) GetBonusMp() int32   { return ch.bonusMp }
func (ch *Character) GetInvincible() bool { return ch.invincible }
func (ch *Character) GetGender() uint8    { return ch.look.gender }
func (ch *Character) GetSkinColor() uint8 { return ch.look.skinColor }
func (ch *Character) GetFace() uint32     { return ch.look.face }
func (ch *Character) GetHair() uint32     { return ch.look.hair }

func (ch *Character) updateLook() {
	ch.listener.OnUpdateCharacterLook(ch)
	ch.messenger.shareLook()
}

func (ch *Character) SetGender(gender uint8) {
	if ch.look.gender == gender {
		return
	}
	ch.look.gender = gender
	ch.updateLook()
}

func (ch *Character) SetHair(id uint32) {
	if ch.look.hair == id {
		return
	}
	ch.look.hair = id
	ch.listener.OnUpdateStats(ch, map[constant.Stat]int32{
		constant.StatHair: int32(id),
	}, false)
	ch.updateLook()
}

func (ch *Character) SetFace(id uint32) {
	if ch.look.face == id {
		return
	}
	ch.look.face = id
	ch.listener.OnUpdateStats(ch, map[constant.Stat]int32{
		constant.StatFace: int32(id),
	}, false)
	ch.updateLook()
}

func (ch *Character) SetSkin(color uint8) {
	if ch.look.skinColor == color {
		return
	}
	ch.look.skinColor = color
	ch.listener.OnUpdateStats(ch, map[constant.Stat]int32{
		constant.StatSkin: int32(color),
	}, false)
	ch.updateLook()
}

func (ch *Character) GetLevel() uint8 { return ch.level }
func (ch *Character) GetExp() uint32  { return ch.exp }
func (ch *Character) GetSpawnPoint() uint8 {
	mapInstance := ch.GetMap()
	if mapInstance != nil && mapInstance.wz != nil {
		return mapInstance.wz.FindClosestPortalSpawnID(ch.position)
	}
	return 0
}

func (ch *Character) SetHp(v uint32, notify bool) {
	wasAlive := ch.IsAlive()
	if max := ch.GetMaxHp(); v > max {
		v = max
	}
	ch.hp = v
	if notify {
		ch.listener.OnUpdateStats(ch, map[constant.Stat]int32{constant.StatHP: int32(ch.GetHp())}, false)
	}
	ch.ShowBerserk()

	if wasAlive && !ch.IsAlive() {
		ch.die()
	}
}

// ShowBerserk shows the Berserk aura to the character and its map when it turns on or off; the client does not
// draw it for others by itself. Without a map, as while loading, nobody can be shown, so the state waits for login.
func (ch *Character) ShowBerserk() {
	on := ch.inBerserk()
	if on == ch.berserk || ch.GetMap() == nil {
		return
	}
	ch.berserk = on
	flag := uint8(0)
	if on {
		flag = 1
	}
	ch.listener.OnShowSelfSkillEffect(ch, pconst.SkillEffectTypeCast, uint32(constant.SkillBerserk), uint8(ch.skills.Level(uint32(constant.SkillBerserk))), &flag)
}

func (ch *Character) die() {
	ch.summons.Clear()
	if ch.stateMachine != nil {
		ch.stateMachine.CallHook("on_player_dead", ch)
	}
	ch.deathPenalty()
}

func (ch *Character) deathPenalty() {
	m := ch.GetMap()
	if m == nil || m.wz == nil || m.wz.KeepsExpOnDeath || ch.class.Advancement() == 0 || ch.gameWorld == nil {
		return
	}
	if charm := ch.inventory.cashItem(constant.ItemTraitSafetyCharm); charm != nil && ch.inventory.RemoveByItemIDCount(charm.GetModel().GetID(), 1) {
		ch.listener.OnSafetyCharmUsed(ch, uint8(min(ch.inventory.GetCountByItemID(charm.GetModel().GetID()), 0xFF)))
	} else if needed := ch.gameWorld.GetResources().GetExpNeededForLevel(ch.level); needed > 0 {
		rate := 0.01
		if !m.wz.IsTown && !m.wz.Limits(constant.FieldLimitRegularExpLoss) {
			decRate := 0.2
			if ch.class.Of(constant.ClassBowman) {
				decRate = 0.08
			}
			rate = decRate/float64(max(ch.stats.base.luk, 1)) + 0.05
		}
		lost := uint32(float64(needed) * rate)
		exp := uint32(0)
		if ch.exp > lost {
			exp = ch.exp - lost
		}
		ch.exp = min(exp, needed-1)
	}
	ch.listener.OnUpdateStats(ch, map[constant.Stat]int32{constant.StatEXP: int32(ch.exp)}, false)
}

func (ch *Character) SetMp(v uint32, notify bool) {
	if max := ch.GetMaxMp(); v > max {
		v = max
	}
	ch.mp = v
	if !notify {
		return
	}
	ch.listener.OnUpdateStats(ch, map[constant.Stat]int32{constant.StatMP: int32(ch.GetMp())}, false)
}

func (ch *Character) SetBonusHp(v int32, notify bool) {
	ch.bonusHp = v
	if ch.GetHp() > ch.GetMaxHp() {
		ch.SetHp(ch.GetMaxHp(), false)
	}
	if notify {
		ch.listener.OnUpdateStats(ch, map[constant.Stat]int32{
			constant.StatHP:    int32(ch.GetHp()),
			constant.StatMaxHP: int32(ch.GetMaxHp()),
		}, false)
	}
}

func (ch *Character) SetBonusMp(v int32, notify bool) {
	ch.bonusMp = v
	if ch.GetMp() > ch.GetMaxMp() {
		ch.SetMp(ch.GetMaxMp(), false)
	}
	if notify {
		ch.listener.OnUpdateStats(ch, map[constant.Stat]int32{
			constant.StatMP:    int32(ch.GetMp()),
			constant.StatMaxMP: int32(ch.GetMaxMp()),
		}, false)
	}
}

func (ch *Character) SetMaxHpPercent(p int16, notify bool) {
	ch.stats.bonus.maxHpPercent = p
	if ch.GetHp() > ch.GetMaxHp() {
		ch.SetHp(ch.GetMaxHp(), false)
	}
	if notify {
		ch.listener.OnUpdateStats(ch, map[constant.Stat]int32{
			constant.StatHP:    int32(ch.GetHp()),
			constant.StatMaxHP: int32(ch.GetMaxHp()),
		}, false)
	}
}

func (ch *Character) SetMaxMpPercent(p int16, notify bool) {
	ch.stats.bonus.maxMpPercent = p
	if ch.GetMp() > ch.GetMaxMp() {
		ch.SetMp(ch.GetMaxMp(), false)
	}
	if notify {
		ch.listener.OnUpdateStats(ch, map[constant.Stat]int32{
			constant.StatMP:    int32(ch.GetMp()),
			constant.StatMaxMP: int32(ch.GetMaxMp()),
		}, false)
	}
}

func (ch *Character) updateMaxHpMp() {
	if ch.GetHp() > ch.GetMaxHp() {
		ch.SetHp(ch.GetMaxHp(), false)
	}
	if ch.GetMp() > ch.GetMaxMp() {
		ch.SetMp(ch.GetMaxMp(), false)
	}
	ch.listener.OnUpdateStats(ch, map[constant.Stat]int32{
		constant.StatHP:    int32(ch.GetHp()),
		constant.StatMaxHP: int32(ch.GetMaxHp()),
		constant.StatMP:    int32(ch.GetMp()),
		constant.StatMaxMP: int32(ch.GetMaxMp()),
	}, false)
}

func (ch *Character) SetInvincible(b bool) { ch.invincible = b }

func (ch *Character) AddHp(amount int) {
	n := int(ch.GetHp()) + amount
	if n < 0 {
		n = 0
	}
	maxHp := int(ch.GetMaxHp())
	if n > maxHp {
		n = maxHp
	}
	ch.SetHp(uint32(n), false)
	ch.listener.OnUpdateStats(ch, map[constant.Stat]int32{constant.StatHP: int32(ch.GetHp())}, false)
}

func (ch *Character) AddMp(amount int) {
	n := int(ch.GetMp()) + amount
	if n < 0 {
		n = 0
	}
	maxMp := int(ch.GetMaxMp())
	if n > maxMp {
		n = maxMp
	}
	ch.SetMp(uint32(n), false)
	ch.listener.OnUpdateStats(ch, map[constant.Stat]int32{constant.StatMP: int32(ch.GetMp())}, false)
}

func (ch *Character) AddHpMp(hpDelta, mpDelta int) {
	nh := int(ch.GetHp()) + hpDelta
	if nh < 0 {
		nh = 0
	}
	maxHp := int(ch.GetMaxHp())
	if nh > maxHp {
		nh = maxHp
	}
	nm := int(ch.GetMp()) + mpDelta
	if nm < 0 {
		nm = 0
	}
	maxMp := int(ch.GetMaxMp())
	if nm > maxMp {
		nm = maxMp
	}
	ch.SetHp(uint32(nh), false)
	ch.SetMp(uint32(nm), false)
	ch.listener.OnUpdateStats(ch, map[constant.Stat]int32{
		constant.StatHP: int32(ch.GetHp()),
		constant.StatMP: int32(ch.GetMp()),
	}, false)
}

func (ch *Character) SetBaseHp(v uint32, notify bool) {
	if v > constant.StatMaxHPMP {
		v = constant.StatMaxHPMP
	}
	ch.baseHp = v
	if ch.GetHp() > ch.GetMaxHp() {
		ch.SetHp(ch.GetMaxHp(), false)
	}
	if notify {
		ch.listener.OnUpdateStats(ch, map[constant.Stat]int32{
			constant.StatHP:    int32(ch.GetHp()),
			constant.StatMaxHP: int32(ch.GetMaxHp()),
		}, false)
	}
}

func (ch *Character) SetBaseMp(v uint32, notify bool) {
	if v > constant.StatMaxHPMP {
		v = constant.StatMaxHPMP
	}
	ch.baseMp = v
	if ch.GetMp() > ch.GetMaxMp() {
		ch.SetMp(ch.GetMaxMp(), false)
	}
	if notify {
		ch.listener.OnUpdateStats(ch, map[constant.Stat]int32{
			constant.StatMP:    int32(ch.GetMp()),
			constant.StatMaxMP: int32(ch.GetMaxMp()),
		}, false)
	}
}

func (ch *Character) AddBaseHp(amount uint32, notify bool) {
	ch.lifeCore.AddBaseHp(amount)
	if ch.GetHp() > ch.GetMaxHp() {
		ch.SetHp(ch.GetMaxHp(), false)
	}
	if notify {
		ch.listener.OnUpdateStats(ch, map[constant.Stat]int32{
			constant.StatHP:    int32(ch.GetHp()),
			constant.StatMaxHP: int32(ch.GetMaxHp()),
		}, false)
	}
}

func (ch *Character) AddBaseMp(amount uint32, notify bool) {
	ch.lifeCore.AddBaseMp(amount)
	if ch.GetMp() > ch.GetMaxMp() {
		ch.SetMp(ch.GetMaxMp(), false)
	}
	if notify {
		ch.listener.OnUpdateStats(ch, map[constant.Stat]int32{
			constant.StatMP:    int32(ch.GetMp()),
			constant.StatMaxMP: int32(ch.GetMaxMp()),
		}, false)
	}
}

const (
	clockTimer        = "clock"
	mapTimeLimitTimer = "map_time_limit"
)

func (ch *Character) limitStay(m *Map) {
	ch.listener.OnClock(ch, int32(m.wz.TimeLimit/time.Second))
	ch.AddTimer(mapTimeLimitTimer, m.wz.TimeLimit, false, func() {
		if ch.GetMap() != m {
			return
		}
		target := ch.gameWorld.Systems().Get[*MapSystem]().Find(m.StateMachine(), m.wz.ForcedReturn)
		if target == nil {
			log.Printf("map %d time limit: forced return map %d not found", m.GetMapID(), m.wz.ForcedReturn)
			return
		}
		if err := ch.Warp(nil, target, 0); err != nil {
			log.Printf("map %d time limit: return character %d: %v", m.GetMapID(), ch.GetID(), err)
		}
	})
}

func (ch *Character) Warp(ctx actor.Context, targetMap *Map, spawnPoint uint8) error {
	if ch.gameWorld == nil {
		return fmt.Errorf("no game world")
	}
	return ch.gameWorld.Systems().Get[*MapSystem]().Warp(ctx, ch, targetMap, spawnPoint, nil)
}

func (ch *Character) EnterPortal(ctx actor.Context, portalName string) error {
	m := ch.GetMap()
	if m == nil {
		return fmt.Errorf("not on a map")
	}
	portal := m.FindPortalByName(portalName)
	if portal == nil || portal.wz == nil || ch.Occupied() {
		ch.listener.OnUnlockAction(ch)
		return nil
	}
	if portal.wz.Position.DistanceSq(ch.position) > 40000 && !ch.ActsAsGM() {
		ch.listener.OnUnlockAction(ch)
		return fmt.Errorf("portal %q is too far", portal.wz.Name)
	}

	if scriptName := portal.Script(); scriptName != "" {
		root := m.GetLuaRoot()
		if root == nil {
			ch.listener.OnUnlockAction(ch)
			return fmt.Errorf("root lua state not found")
		}
		scriptPath := fmt.Sprintf("script/portal/%s.lua", scriptName)
		thread, err := luax.NewThread(root, scriptPath)
		if err != nil {
			ch.listener.OnScriptError(ch, scriptPath, err)
			ch.listener.OnUnlockAction(ch)
			return fmt.Errorf("portal script thread: %w", err)
		}
		luax.SetConfiguration(thread, luax.Configuration{
			ActorContext: ctx,
			ActorPID:     m.LogicActorPID(),
		})
		luax.CallAsync(ctx, root, thread, "on_enter", ch, portal).Do(func([]lua.LValue) error {
			if ch.dialog.Thread() == nil {
				ch.listener.OnUnlockAction(ch)
			}
			return nil
		}).OnError(func(err error) {
			log.Printf("portal script %s failed: %v", scriptPath, err)
			ch.listener.OnScriptError(ch, scriptPath, err)
			if ch.dialog.Thread() == nil {
				ch.listener.OnUnlockAction(ch)
			}
		})
		return nil
	}

	targetMap := ch.gameWorld.Systems().Get[*MapSystem]().Find(m.StateMachine(), uint32(portal.wz.TargetMapId))
	if targetMap == nil {
		ch.listener.OnFieldTransferRefused(ch, pconst.FieldTransferUnavailable)
		return nil
	}
	if targetMap.wz != nil && ch.level < targetMap.wz.LevelLimit && !ch.ActsAsGM() {
		ch.listener.OnFieldTransferRefused(ch, pconst.FieldTransferUnavailable)
		return fmt.Errorf("map %d needs level %d", targetMap.wz.ID, targetMap.wz.LevelLimit)
	}
	targetPortal := targetMap.FindPortalByName(portal.wz.Target)
	if targetPortal == nil || targetPortal.wz == nil {
		return ch.Warp(ctx, targetMap, 0)
	}
	return ch.Warp(ctx, targetMap, targetPortal.wz.ID)
}

func (ch *Character) Revive(ctx actor.Context, byWheel bool) error {
	m := ch.GetMap()
	if m == nil || m.wz == nil {
		return fmt.Errorf("not on a map")
	}
	if ch.GetHp() > 0 {
		ch.listener.OnUpdateStats(ch, nil, true)
		return nil
	}

	if wheel := ch.wheel(); byWheel && wheel != nil && ch.inventory.RemoveByItemIDCount(wheel.GetModel().GetID(), 1) {
		left := ch.inventory.GetCountByItemID(wheel.GetModel().GetID())
		ch.listener.OnMessage(ch, constant.MsgLightBlueText, fmt.Sprintf("운명의 수레바퀴를 1개 소비하여 현재 맵에서 부활하였습니다. (%d개 남음)", left))
		return ch.reviveOn(ctx, m, ch.GetMaxHp()*40/100)
	}

	targetMap := ch.gameWorld.Systems().Get[*MapSystem]().Find(m.StateMachine(), uint32(m.wz.ReturnMapId))
	if targetMap == nil {
		ch.listener.OnUpdateStats(ch, nil, true)
		return fmt.Errorf("return map %d not found", m.wz.ReturnMapId)
	}

	return ch.reviveOn(ctx, targetMap, 50)
}

func (ch *Character) reviveOn(ctx actor.Context, targetMap *Map, hp uint32) error {
	ch.SetHp(hp, false)
	ch.stance = constant.StanceDefaultValue
	ch.listener.OnUpdateStats(ch, map[constant.Stat]int32{
		constant.StatHP: int32(ch.GetHp()),
	}, true)
	if ch.stateMachine != nil {
		ch.stateMachine.CallHook("on_player_revive", ch)
	}
	return ch.Warp(ctx, targetMap, 0)
}

func (ch *Character) wheel() Item {
	m := ch.GetMap()
	if m == nil || m.wz == nil || m.wz.WheelBlocked {
		return nil
	}
	return ch.inventory.cashItem(constant.ItemTraitWheelOfDestiny)
}

func (ch *Character) ShowWheel(tombstone types.Point[int32]) {
	if wheel := ch.wheel(); wheel != nil && ch.GetHp() == 0 {
		ch.listener.OnShowWheel(ch, wheel.GetModel().GetID(), tombstone)
	}
}

// Relocate takes the character through a portal to the portal of the same map it leads to. The client looks that one up
// by name and stays where it is when the map has none; Warp places a character at a portal itself.
func (ch *Character) Relocate(portalID uint8) error {
	m := ch.GetMap()
	if m == nil {
		return fmt.Errorf("not on a map")
	}
	portal := m.FindPortal(portalID)
	if portal == nil {
		return fmt.Errorf("invalid portal %d", portalID)
	}
	destination := m.FindPortalByName(portal.wz.Target)
	if destination == nil {
		return fmt.Errorf("portal %q leads to no portal of map %d", portal.wz.Name, m.GetMapID())
	}
	ch.stance = constant.StanceDefaultValue
	beforePosition := ch.moveTo(m, destination.wz.Position)
	if ch.listener != nil {
		ch.listener.OnFieldRelocate(ch, portalID)
		ch.listener.OnPlayerMove(ch, beforePosition, []dto.MoveFragment{
			&dto.TeleportMovement{
				BasicMovement: &dto.BasicMovement{
					Command: 3,
					Stance:  ch.stance,
				},
				Position: ch.position,
			},
		})
		ch.listener.OnUpdateStats(ch, nil, true)
	}
	return nil
}

// Follow takes the character to the named character on this channel, at the portal closest to where it stands: the
// client places a character entering a map only at a portal.
func (ch *Character) Follow(name string) {
	dispatch := ch.gameWorld.Systems().Get[*DispatchSystem]()
	targetID, found := dispatch.FindCharacterID(name)
	if !found || targetID == ch.GetID() {
		ch.Message("이 채널에 없는 캐릭터입니다: " + name)
		return
	}
	dispatch.Ask(ch.GetID(), targetID, func(target *Character) func(ctx actor.Context) {
		targetMap := target.GetMap()
		if targetMap == nil {
			return nil
		}
		spawnPoint := targetMap.wz.FindClosestPortalID(target.position)
		return func(ctx actor.Context) {
			err := ch.Warp(ctx, targetMap, spawnPoint)
			if err != nil {
				ch.Message(fmt.Sprintf("따라가기 실패: %v", err))
			}
		}
	}, func(actor.Context) {
		ch.Message("이 채널에 없는 캐릭터입니다: " + name)
	})
}

func (ch *Character) EnterInnerPortal(portalName string, to types.Vector2[int16]) error {
	m := ch.GetMap()
	if m == nil {
		return fmt.Errorf("not on a map")
	}
	portal := m.FindPortalByName(portalName)
	if portal == nil || portal.wz == nil {
		return fmt.Errorf("portal %q not found", portalName)
	}
	if portal.wz.Position.DistanceSq(ch.position) > 22500 && !ch.HasRoleAtLeast(constant.RoleAdmin) {
		return fmt.Errorf("portal %q is too far", portalName)
	}
	ch.moveTo(m, to)
	return nil
}

func (ch *Character) reported(x, y int) types.Point[int16] {
	const reach = 500
	if max(x-int(ch.position.X), int(ch.position.X)-x, y-int(ch.position.Y), int(ch.position.Y)-y) > reach {
		return ch.position
	}
	return types.Point[int16]{X: int16(x), Y: int16(y)}
}

func (ch *Character) moveTo(m *Map, pos types.Vector2[int16]) types.Vector2[int16] {
	before := ch.position
	ch.position = pos
	for _, summon := range ch.summons.All() {
		if summon == nil || summon.owner != ch {
			continue
		}
		if summon.movementType != constant.SummonMoveFollow && summon.movementType != constant.SummonMoveCircleFollow {
			continue
		}
		summonBefore := summon.position
		summon.position = pos
		m.OnMoved(summon, summonBefore)
	}
	m.OnMoved(ch, before)
	return before
}

func (ch *Character) Send(p types.Packet, policy types.SendPolicy) error {
	if ch.sendable == nil || ch.scene.hold(p, policy) {
		return nil
	}
	return ch.sendable.Send(p, policy)
}

func (ch *Character) IsHidden() bool {
	return ch.gm.hidden
}

func (ch *Character) SetHidden(hidden bool) {
	if ch.gm.hidden == hidden {
		return
	}
	ch.gm.hidden = hidden
	ch.listener.OnHiddenChanged(ch, hidden)
}

// Occupied is true while the character is dead, in an NPC conversation or shop, or in a shop or mini game room;
// it may not then talk to NPCs, move items, open a room, or leave the map. A trade does not count.
func (ch *Character) Occupied() bool {
	if !ch.IsAlive() || ch.dialog.Busy() {
		return true
	}
	switch ch.miniRoom.(type) {
	case nil, *Trade:
		return false
	}
	return true
}

func (ch *Character) GetID() uint32 {
	return ch.id
}

func (ch *Character) dropOwner() (uint32, constant.DropType) {
	if ch == nil {
		return 0, constant.DropTypeFFA
	}
	if ch.party.ID() != nil {
		return ch.id, constant.DropTypeParty
	}
	return ch.id, constant.DropTypeOwnerOnly
}

func (ch *Character) MarkLoggedOut() <-chan *internal.CharacterSaveEntry {
	ch.session.logoutEntry = make(chan *internal.CharacterSaveEntry, 1)
	ch.session.loggedOut.Store(true)
	return ch.session.logoutEntry
}

func (ch *Character) LoggedOut() bool {
	return ch.session.loggedOut.Load()
}

// An RPC reply returns to the actor that sent the request, which the character may have left by moving maps.
// Post runs fn on the actor that owns the character now. It skips fn once the character has left the channel or
// logged in again; unsettled requests are settled after that login.
func (ch *Character) Post(fn func(actx actor.Context)) {
	ch.gameWorld.Systems().Get[*DispatchSystem]().Visit(ch.GetID(), func(actx actor.Context, current *Character) {
		if current != ch {
			return
		}
		fn(actx)
	})
}

func (ch *Character) GetPK() uint32 {
	return ch.id
}

func (ch *Character) GetRole() constant.CharacterRole {
	return ch.role
}

func (ch *Character) GetName() string {
	return ch.name
}

func (ch *Character) Message(message string) {
	ch.listener.OnMessage(ch, constant.MsgLightBlueText, message)
}

func (ch *Character) HasRoleAtLeast(role constant.CharacterRole) bool {
	return ch.role >= role
}

func (inv *Inventory) SetMeso(meso int32) {
	if meso < 0 {
		inv.meso = 0
		return
	}
	inv.meso = meso
}

func (ch *Character) remainingExpToMaxLevel() uint32 {
	if ch == nil || ch.level >= 200 {
		return 0
	}
	if ch.gameWorld == nil {
		return ^uint32(0)
	}
	resources := ch.gameWorld.GetResources()
	if resources == nil {
		return ^uint32(0)
	}

	var cap uint32
	if needed := resources.GetExpNeededForLevel(ch.level); needed > ch.exp {
		cap = needed - ch.exp
	}
	for lvl := ch.level + 1; lvl < 200; lvl++ {
		need := resources.GetExpNeededForLevel(lvl)
		if cap > ^uint32(0)-need {
			return ^uint32(0)
		}
		cap += need
	}
	return cap
}

func (ch *Character) AddExp(exp uint32) {
	if exp == 0 {
		return
	}
	ch.addExpUnchecked(exp)
}

func (ch *Character) addExpUnchecked(exp uint32) {
	exp = min(exp, ^uint32(0)-ch.exp)
	exp = min(exp, ch.remainingExpToMaxLevel())
	if exp == 0 {
		return
	}
	ch.family.gainProgress(exp)
	ch.exp += exp
	ch.expReachedAt = clock.Now()
	ch.listener.OnExpGain(ch, exp)

	if !ch.tryLevelUp() {
		ch.listener.OnUpdateStats(ch, map[constant.Stat]int32{
			constant.StatEXP: int32(ch.exp),
		}, false)
	}
}

func (ch *Character) ComputeMobKillExp(raw uint32) uint32 {
	if ch == nil || raw == 0 {
		return 0
	}
	mulClamp := func(a, b uint32) uint32 {
		if a == 0 || b == 0 {
			return 0
		}
		if a > ^uint32(0)/b {
			return ^uint32(0)
		}
		return a * b
	}

	exp := raw
	if rate := max(ch.stats.bonus.expRate, int16(ch.family.ExpRate())); rate > 0 {
		exp = mulClamp(exp, uint32(rate)) / 100
	}
	exp = mulClamp(exp, uint32(ch.buffs.HolySymbolExpRate())) / 100
	exp = mulClamp(exp, uint32(100+ch.inventory.bonusExp.Percent())) / 100
	if ch.debuffs.Has(constant.DebuffFlagCurse) {
		exp /= 2
	}
	if gw := ch.gameWorld; gw != nil {
		if r := gw.GetExpRate(); r > 0 {
			exp = mulClamp(exp, uint32(r))
		}
	}
	return exp
}

func (ch *Character) tryLevelUp() bool {
	if ch.gameWorld == nil {
		return false
	}

	resources := ch.gameWorld.GetResources()
	if resources == nil {
		return false
	}

	if ch.level >= 200 {
		return false
	}

	oldLevel := ch.level
	remainingExp := ch.exp
	targetLevel := ch.level

	for targetLevel < 200 {
		expNeeded := resources.GetExpNeededForLevel(targetLevel)
		if expNeeded == 0 {
			break
		}

		if remainingExp < expNeeded {
			break
		}

		remainingExp -= expNeeded
		targetLevel++
	}

	if targetLevel == oldLevel {
		return false
	}

	mapInstance := ch.GetMap()
	if mapInstance == nil {
		return false
	}

	root := mapInstance.GetLuaRoot()
	if root == nil {
		return false
	}

	ch.exp = remainingExp
	ch.SetLevel(targetLevel)
	levelDiff := int(targetLevel) - int(oldLevel)
	if levelDiff >= 1 {
		if thread, err := luax.NewThread(root, constant.CharacterHookScriptPath); err == nil {
			luax.CallAsync(nil, root, thread, "on_level_up", ch, int32(oldLevel), int32(targetLevel))
		}

		stats := map[constant.Stat]int32{
			constant.StatLevel:       int32(ch.level),
			constant.StatEXP:         int32(ch.exp),
			constant.StatMaxHP:       int32(ch.GetMaxHp()),
			constant.StatMaxMP:       int32(ch.GetMaxMp()),
			constant.StatHP:          int32(ch.GetHp()),
			constant.StatMP:          int32(ch.GetMp()),
			constant.StatAvailableAP: int32(ch.points.ap),
			constant.StatAvailableSP: int32(ch.points.sp),
		}
		ch.listener.OnUpdateStats(ch, stats, false)
		for i := 0; i < levelDiff; i++ {
			ch.listener.OnShowEffect(ch, response.EffectTypeLevelUp)
		}
		ch.quests.RunAutoTriggers(nil, AutoQuestTriggerLevelUp, 0)
		if targetLevel == 200 {
			ch.celebrateMaxLevel()
		}
	}
	return true
}

func (ch *Character) SetLevel(newLevel uint8) {
	if newLevel < 1 {
		newLevel = 1
	}
	if newLevel > 200 {
		newLevel = 200
	}

	if newLevel == ch.level {
		return
	}

	oldLevel := ch.level
	ch.level = newLevel
	ch.expReachedAt = clock.Now()
	ch.NotifyLevelClassChanged()
	if newLevel < oldLevel {
		if ch.gameWorld != nil {
			resources := ch.gameWorld.GetResources()
			if resources != nil {
				if newLevel > 1 {
					ch.exp = resources.GetExpNeededForLevel(newLevel - 1)
				} else {
					ch.exp = 0
				}
			}
		}
	}

	ch.listener.OnUpdateStats(ch, map[constant.Stat]int32{
		constant.StatLevel: int32(ch.level),
		constant.StatEXP:   int32(ch.exp),
	}, false)
}

func (ch *Character) SpawnMist(skill *SkillEntry, spec mistSpec) *Mist {
	m := ch.GetMap()
	if m == nil {
		return nil
	}
	ld := skill.wz.GetLevelData(skill.Level())
	if ld == nil {
		return nil
	}
	if spec.bounds == (types.Rect[int32]{}) {
		spec.bounds = ld.Area(int32(ch.position.X), int32(ch.position.Y), ch.stance%2 != 0)
	}

	mist := &Mist{
		objectCore:   ObjectCore{position: ch.position},
		causer:       ch.GetID(),
		skillWz:      skill.wz,
		skillLevel:   uint8(skill.Level()),
		carnivalTeam: constant.CarnivalTeamNone,
		skillDelay:   8,
	}
	if team := ch.carnival.Team(); team != nil {
		mist.carnivalTeam = team.teamID
	}
	mist.spread(m, spec)
	return mist
}
