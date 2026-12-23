package sim

import (
	"slices"
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/dto"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/types"
)

// fieldTick is how often the game server's field refills its mobs (Map.TickMobSpawns runs on the field's update).
const fieldTick = time.Second

// field is one map of the world: its mobs, the drops on its ground, and its spawn points. It stays when the bot
// leaves, as the game server's field does.
type field struct {
	w        *World
	id       uint32
	wz       *wz.Map
	mobs     map[uint32]*mob
	drops    map[uint32]*drop
	npcs     []*dto.Npc
	spawns   []*spawnPoint
	refilled time.Time
	oid      uint32
}

type mob struct {
	oid      uint32
	model    *wz.Mob
	spawn    *spawnPoint
	pos      types.Vector2[int16]
	stance   uint8
	foothold int16
	hp, mp   uint32

	skills    []*mobSkill
	pending   *mobSkill
	pendingAt time.Time
	buffs     map[constant.MobBuffFlag]*mobBuff
}

type drop struct {
	oid    uint32
	itemID uint32
	count  uint16
	meso   int32
	pos    types.Vector2[int16]
}

// spawnPoint is a mob spawn of the map and when it may put out its mob again (services/game MobSpawn).
type spawnPoint struct {
	wz     wz.MobSpawn
	alive  int
	nextAt time.Time
}

// field is map id, made the first time the bot enters it and filled with a mob at every spawn point (Map.Respawn).
func (w *World) field(id uint32) *field {
	if f, ok := w.fields[id]; ok {
		return f
	}
	model := w.wz.Maps[id]
	f := &field{w: w, id: id, wz: model, mobs: make(map[uint32]*mob), drops: make(map[uint32]*drop)}
	w.fields[id] = f
	if model == nil {
		return f
	}
	keys := make([]uint32, 0, len(model.MobSpawns))
	for key := range model.MobSpawns {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		f.spawns = append(f.spawns, &spawnPoint{wz: model.MobSpawns[key]})
	}
	npcKeys := make([]uint32, 0, len(model.NpcSpawns))
	for key := range model.NpcSpawns {
		npcKeys = append(npcKeys, key)
	}
	slices.Sort(npcKeys)
	for _, key := range npcKeys {
		s := model.NpcSpawns[key]
		f.oid++
		f.npcs = append(f.npcs, &dto.Npc{OID: f.oid, NpcId: s.ID, Position: s.Position, Foothold: s.Foothold, Rx0: s.RenderX0, Rx1: s.RenderX1, Cy: s.CollisionY})
	}
	for _, s := range f.spawns {
		if s.wz.MobTime >= 0 {
			f.spawnFrom(s)
		}
	}
	f.refilled = w.now
	return f
}

// enter shows the bot the field it came into: its NPCs, its mobs, which the bot controls as the only one there, and
// the drops on its ground.
func (f *field) enter() {
	for _, n := range f.npcs {
		f.w.send(&response.SpawnNpc{NPC: n, Visible: true})
	}
	for _, oid := range f.mobOIDs() {
		m := f.mobs[oid]
		f.w.send(&response.SpawnMob{Mob: m.dto()})
		f.w.send(&response.StartControlMob{Mob: m.dto()})
	}
	for _, oid := range f.dropOIDs() {
		f.showDrop(f.drops[oid], constant.DropItemAnimationTypeNone)
	}
}

// refill puts out mobs once per MobSpawnInterval, up to MobLimit, from the spawn points taken in random order
// (services/game Map.TickMobSpawns).
func (f *field) refill() {
	if f.wz == nil || f.w.now.Sub(f.refilled) < f.wz.MobSpawnInterval {
		return
	}
	f.refilled = f.w.now
	divisor := max(f.wz.MobSpawnQuotaDivisor, 1)
	quota := (f.wz.MobLimit - len(f.mobs)) / divisor
	order := slices.Clone(f.spawns)
	f.w.rng.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
	for _, s := range order {
		if quota <= 0 {
			break
		}
		if !f.wz.SpawnPointsUnlimited {
			model, ok := f.w.wz.Monsters[s.wz.ID]
			if !ok || !s.ready(f.w.now, model.Mobile) {
				continue
			}
		}
		if f.spawnFrom(s) {
			quota--
		}
	}
}

// ready reports whether the spawn point may put out its mob (services/game MobSpawn.ready).
func (s *spawnPoint) ready(now time.Time, mobile bool) bool {
	if s.wz.MobTime < 0 || now.Before(s.nextAt) {
		return false
	}
	if s.wz.MobTime == 0 && mobile {
		return s.alive < 2
	}
	return s.alive < 1
}

// removed counts the spawn point's mob gone and sets when it puts out the next (services/game MobSpawn.removed).
func (s *spawnPoint) removed(now time.Time, players int, delayRate float64, coin bool) {
	s.alive = max(0, s.alive-1)
	if s.wz.FieldBoss {
		s.nextAt = now.Add(s.wz.MobTime)
		return
	}
	delay := time.Duration(max(2000, 4000-400*players)) * time.Millisecond
	if coin {
		delay *= 2
	}
	delay = time.Duration(float64(delay) * delayRate)
	s.nextAt = now.Add(delay + max(0, s.wz.MobTime))
}

// spawnFrom puts the spawn point's mob one pixel above the foothold below its point (services/game
// Map.spawnFrom, Map.SpawnMob).
func (f *field) spawnFrom(s *spawnPoint) bool {
	model, ok := f.w.wz.Monsters[s.wz.ID]
	if !ok {
		return false
	}
	at := s.wz.Position
	if len(s.wz.Positions) > 0 {
		at = s.wz.Positions[f.w.rng.IntN(len(s.wz.Positions))]
	}
	pos := types.Point[int16]{X: at.X, Y: at.Y - 1}
	foothold := s.wz.Foothold
	if fh, y, ok := f.wz.FootholdBelow(pos); ok {
		if foothold == 0 {
			foothold = fh.ID
		}
		pos.Y = y - 1
	}
	f.oid++
	m := &mob{oid: f.oid, model: model, spawn: s, pos: types.Vector2[int16]{X: pos.X, Y: pos.Y}, stance: 5, foothold: foothold,
		hp: uint32(max(0, model.MaxHP)), mp: uint32(max(0, model.MaxMP)), skills: f.w.mobSkills(model)}
	f.mobs[m.oid] = m
	s.alive++
	if f.w.here == f {
		f.w.send(&response.SpawnMob{Mob: m.dto(), SpawnType: constant.MobSpawnTypeAnimate})
		f.w.send(&response.StartControlMob{Mob: m.dto()})
	}
	return true
}

func (m *mob) dto() *dto.Mob {
	d := &dto.Mob{OID: m.oid, MobId: m.model.ID, Position: m.pos, Stance: m.stance, Foothold: m.foothold,
		Hp: m.hp, MaxHp: uint32(max(0, m.model.MaxHP)), Mp: m.mp, MaxMp: uint32(max(0, m.model.MaxMP))}
	flags := make([]constant.MobBuffFlag, 0, len(m.buffs))
	for flag := range m.buffs {
		flags = append(flags, flag)
	}
	slices.Sort(flags)
	for _, flag := range flags {
		d.StatusMask |= int32(flag)
		d.Statuses = append(d.Statuses, dto.MobBuffEntry{X: m.buffs[flag].x, Reason: m.buffs[flag].reason})
	}
	return d
}

// hit takes damage off mob m and kills it at 0 HP; a mob left alive shows its HP to its attacker
// (services/game Mob.TakeDamage).
func (f *field) hit(m *mob, damage uint64) {
	if damage == 0 || m.hp == 0 {
		return
	}
	m.hp -= uint32(min(damage, uint64(m.hp)))
	if m.hp > 0 {
		f.w.send(&response.ShowMobHp{OID: m.oid, Percentage: uint8(uint64(m.hp) * 100 / uint64(max(1, m.model.MaxHP)))})
		return
	}
	f.kill(m)
}

// kill gives the bot the mob's exp, drops its reward, and takes it off the field (services/game Mob.onDead,
// Map.RemoveMob).
func (f *field) kill(m *mob) {
	exp := uint64(m.model.EXP)
	if b, ok := m.buffs[constant.MobBuffShowdown]; ok {
		exp = exp * uint64(100+int(b.x)) / 100
	}
	// A Holy Symbol on a character with no party in the map gives a third of its x (services/game Buffs.HolySymbolExpRate).
	if x, ok := f.w.me.Buff(constant.BuffFlagHolySymbol); ok && x > 0 {
		exp = exp * uint64(150+x) / 150
	}
	if _, cursed := f.w.debuffs[constant.DebuffFlagCurse]; cursed {
		exp /= 2
	}
	f.w.gainExp(exp * uint64(f.w.rates.Exp))
	f.w.haul.Kills[m.model.ID]++
	f.dropReward(m)
	delete(f.mobs, m.oid)
	f.w.send(&response.DieMob{OID: m.oid, AnimationType: constant.MobDieAnimationTypeFadeOut})
	m.spawn.removed(f.w.now, 1, f.wz.MobRespawnDelayRate, f.w.rng.IntN(2) == 0)
}

// dropReward rolls the mob's drop rows and the global ones at the server's drop rate (a bot has no drop bonus, so
// both take the rate alone) and puts what drops on the ground around the mob, every 25 px out from it by turns
// (services/game Mob.dropItems). What a quest asks for, named by a mob's row or registered to its item, drops for none
// who is not on it, as the character never is; a global row needs only its own.
func (f *field) dropReward(m *mob) {
	type rolled struct {
		itemID uint32
		count  uint16
		meso   int32
	}
	var drops []rolled
	var rows []wz.Drop
	for _, row := range f.w.wz.MobDrops[m.model.ID] {
		if f.w.wz.DropQuest(row) == 0 {
			rows = append(rows, row)
		}
	}
	for _, g := range f.w.wz.GlobalDrops {
		if g.Quest == 0 && g.IsAvailableAt(f.id) && g.IsAvailableFor(m.model) {
			rows = append(rows, g.Drop)
		}
	}
	for _, row := range rows {
		prob := float64(row.Prob) * f.w.rates.Drop
		if f.w.rng.Float64() > min(prob, 1) {
			continue
		}
		if row.Item == 0 {
			count := int32(float64(row.MesoAt(f.w.rng.Float64())) * f.w.rates.Meso)
			if count > 0 {
				drops = append(drops, rolled{meso: count})
			}
			continue
		}
		if f.w.wz.Items[row.Item] == nil {
			continue
		}
		drops = append(drops, rolled{itemID: row.Item, count: row.CountAt(f.w.rng.Float64())})
	}
	f.w.haul.Dropped += len(drops)
	spacing := int16(25)
	if m.model.ExplosiveReward {
		spacing = 40
	}
	for d, r := range drops {
		n := int16(d + 1)
		at := m.pos
		if n%2 == 0 {
			at.X += spacing * (n + 1) / 2
		} else {
			at.X -= spacing * (n / 2)
		}
		ground, ok := f.wz.DropPoint(types.Point[int16]{X: at.X, Y: at.Y})
		if !ok {
			ground = types.Point[int16]{X: m.pos.X, Y: m.pos.Y}
		}
		f.oid++
		dr := &drop{oid: f.oid, itemID: r.itemID, count: r.count, meso: r.meso, pos: types.Vector2[int16]{X: ground.X, Y: ground.Y}}
		f.drops[dr.oid] = dr
		f.showDrop(dr, constant.DropItemAnimationTypeLooting)
		f.w.At(f.w.now.Add(constant.ItemExpireTime), func() { f.expire(dr) })
	}
}

// expire takes away drop dr if it still lies where it fell, as the server does a mob's drop ItemExpireTime after it
// fell (services/game map_everlast.go: an everlast map keeps only what players drop).
func (f *field) expire(dr *drop) {
	if f.drops[dr.oid] != dr {
		return
	}
	delete(f.drops, dr.oid)
	if f.w.here == f {
		f.w.send(&response.RemoveItem{Mode: constant.RemoveItemTypeExpired, OID: dr.oid})
	}
}

func (f *field) showDrop(dr *drop, animation constant.DropItemAnimationType) {
	if dr.itemID == 0 {
		f.w.send(&response.SpawnMeso{ID: dr.oid, Animation: animation, Count: dr.meso, DropType: constant.DropTypeOwnerOnly,
			OwnerID: f.w.me.CharID, SpawnedPoint: dr.pos, Position: dr.pos})
		return
	}
	f.w.send(&response.SpawnItem{ID: dr.oid, Animation: animation, DropType: constant.DropTypeOwnerOnly, ItemModel: f.w.wz.Items[dr.itemID],
		Position: dr.pos, OwnerID: f.w.me.CharID, SpawnedPoint: dr.pos})
}

func (f *field) mobOIDs() []uint32 {
	oids := make([]uint32, 0, len(f.mobs))
	for oid := range f.mobs {
		oids = append(oids, oid)
	}
	slices.Sort(oids)
	return oids
}

func (f *field) dropOIDs() []uint32 {
	oids := make([]uint32, 0, len(f.drops))
	for oid := range f.drops {
		oids = append(oids, oid)
	}
	slices.Sort(oids)
	return oids
}
