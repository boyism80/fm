package sim

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/dto"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
)

// handle is the game server's answer to a packet the bot sends. While the world plays back the recorded making of
// the character the recording holds the answers, so the world answers nothing.
func (w *World) handle(pkt bot.Outbound) {
	if w.replaying {
		return
	}
	switch p := pkt.(type) {
	case *request.MovePlayer:
		w.me.Place(p)
	case *request.MoveMob:
		w.moveMob(p)
	case *request.Attack:
		w.attack(&p.CloseAttackInfo, false)
	case *request.RangedAttack:
		w.attack(&p.RangedAttackInfo, false)
	case *request.MagicAttack:
		w.attack(&p.MagicAttackInfo, true)
	case *request.SummonAttack:
		w.summonAttack(p)
	case *request.MoveSummon:
	case *request.Damaged:
		w.damaged(p)
	case *request.UseItem:
		w.useItem(p)
	case *request.HealOverTime:
		w.heal(p)
	case *request.ItemLoot:
		w.loot(p)
	case *request.SummonPet:
		w.summonPet(p)
	case *request.MovePet:
		w.movePet(p)
	case *request.PetLoot:
		w.petLoot(p)
	case *request.PetFood:
		w.feedPet(p)
	case *request.UseCashItem:
		w.teachPet(p)
	case *request.ActiveSkill:
		w.cast(p)
	case *request.CancelBuff:
		w.cancel(uint32(p.SourceID))
	case *request.NormalChat:
		w.command(p.Message)
	case *request.NpcClick:
		w.openShop(p.OID)
	case *request.NpcShop:
		w.trade(p)
	case *request.Warp:
		w.leave(p)
	case *request.DistributeAP:
		w.raiseStat(constant.Stat(p.StatType))
	case *request.DistributeSP:
		w.raiseSkill(p.SkillID)
	default:
		w.unanswered[strings.TrimPrefix(fmt.Sprintf("%T", pkt), "*request.")]++
	}
}

// moveMob places a mob the bot controls where its move ends and acknowledges the move with the mob's MP (at least
// 500, or all of it, as the server shows it), with the skill the mob may cast when the bot asks for one, or casts the
// skill the bot casts (services/game handler_move_mob).
func (w *World) moveMob(p *request.MoveMob) {
	m, ok := w.here.mobs[p.OID]
	if !ok {
		return
	}
	m.pos, m.stance, m.foothold = bot.MoveEnd(m.pos, m.stance, m.foothold, p.Movements)
	var chosen *mobSkill
	if constant.MobSkillCastActionInRange(p.Action) {
		w.here.castSkill(m, uint32(p.SkillId), p.SkillLevel, time.Duration(int(p.SkillDelay)*100+450)*time.Millisecond)
	} else if p.ActiveSkill {
		chosen = w.here.chooseSkill(m)
	}
	ack := &response.ControlMoveMob{OID: p.OID, MoveId: p.MovementId, EnabledSkill: p.ActiveSkill, MP: uint16(min(max(m.mp, min(uint32(max(0, m.model.MaxMP)), 500)), 0xFFFF))}
	if chosen != nil {
		ack.SkillId, ack.SkillLevel = uint8(chosen.data.SkillID), chosen.data.Level
	}
	w.send(ack)
}

// attackScripts are what a skill's script does to its user as the attack goes out (services/game script/skill
// on_activated).
var attackScripts = map[constant.SkillID]func(w *World, data *wz.SkillLevelData){
	// Dragon Roar takes x percent of max HP, leaving 1, and stuns its user y seconds (1311006.lua).
	constant.SkillDragonRoar: func(w *World, data *wz.SkillLevelData) {
		if loss := int32(w.me.MaxHP) * int32(data.X) / 100; loss > 0 {
			w.stats(map[constant.Stat]int32{constant.StatHP: max(int32(w.me.HP)-loss, 1)}, false)
		}
		if data.Y > 0 {
			w.debuff(constant.DebuffFlagStun, time.Duration(data.Y)*time.Second, 1, 0, 0)
		}
	},
}

// attack spends the skill's MP and the projectiles a ranged attack throws, lands the hits on the mobs, then runs what
// the attack leaves behind: a combo orb, the MP a spell eats, and the orbs a finisher spends (services/game
// Character.Attack, Character.strike, script/skill/hook.lua on_attack).
func (w *World) attack(payload dto.AttackPayload, magic bool) {
	info := payload.ToAttackInfo()
	if info.FieldKey != w.me.FieldKey || w.me.HP == 0 {
		return
	}
	data := w.levelData(info.Skill)
	if !w.use(info.Skill, data) {
		return
	}
	if script := attackScripts[constant.SkillID(info.Skill)]; script != nil && data != nil {
		script(w, data)
	}
	if info.Ranged && !w.soulArrow() {
		count := uint16(1)
		if data != nil {
			count = uint16(max(1, data.BulletCount, data.AttackCount))
			if data.BulletConsume > 0 {
				count = uint16(data.BulletConsume)
			}
		}
		if _, ok := w.me.Buff(constant.BuffFlagShadowPartner); ok {
			count *= 2
		}
		if !w.shoot(int16(info.Slot), count) {
			return
		}
	}
	var damaged []*mob
	hits := 0
	for _, pair := range info.Damages {
		hits += len(pair.DamagePairs)
		m, ok := w.here.mobs[pair.OID]
		if !ok {
			continue
		}
		var total uint64
		for _, d := range pair.DamagePairs {
			total += uint64(d.Damage)
		}
		if info.Skill == uint32(constant.SkillSanctuary) {
			total = sanctuary(m)
		}
		if total > 0 && m.hp > 0 {
			damaged = append(damaged, m)
		}
		w.here.hit(m, total)
	}

	if len(damaged) > 0 {
		w.addOrb(info.Skill)
		w.addEnergy(hits)
	}
	if info.Skill == uint32(constant.SkillChargedBlow) {
		w.releaseCharge(len(damaged))
	}
	if info.Skill == uint32(constant.SkillShowdown) || info.Skill == uint32(constant.SkillShowdown4221003) {
		w.showdown(info.Skill, damaged, data)
	}
	w.poisonAfter(info.Skill, data, damaged)
	w.venomAfter(info.Skill, damaged)
	if magic {
		w.eatMP(damaged)
	}
	if n, ok := comboFinishers[info.Skill]; ok {
		w.spendOrbs(n)
	}
}

// showdown marks the mobs an attack of Showdown damaged and left alive, each on the skill's prop (100 with none): x
// percent more of their exp to the one who kills them and as much weapon and magic defense, for the skill's time
// (script/lib/combat.lua apply_showdown, services/game Mob.expFor).
func (w *World) showdown(skill uint32, damaged []*mob, data *wz.SkillLevelData) {
	if data == nil || data.X <= 0 || data.Time <= 0 {
		return
	}
	prop := data.Prop
	if prop <= 0 {
		prop = 100
	}
	for _, m := range damaged {
		if m.hp == 0 || w.rng.IntN(100)+1 > prop {
			continue
		}
		for _, flag := range []constant.MobBuffFlag{constant.MobBuffShowdown, constant.MobBuffMdef, constant.MobBuffWdef} {
			w.here.buffMob(m, flag, int16(data.X), skill, data.Time)
		}
	}
}

// damaged takes the damage the bot reports, the bot's own client working out how much a hit does, as the server's
// on_damaged hook does (services/game script/character/hook.lua): Divine Body takes none of it; Power Guard, on a touch
// the bot reports it turned back, takes its whole share, uncapped (reflect_via_power_guard); Magic Guard takes its
// share and the attack's MP burn from MP, and all of the MP it has when that is less; a deadly attack leaves 1 HP and
// 1 MP; else the attack burns its MP and the rest comes off HP. A character recorded invincible takes its hits as
// well: load bots hunt with no invincibility (docs/bot-history.ko.md 2026-12-17). Every hit is answered with the HP,
// one that takes none too, as the server's TakeDamage does.
func (w *World) damaged(p *request.Damaged) {
	hp, mp := int32(w.me.HP), int32(w.me.MP)
	if _, divine := w.me.Buff(constant.BuffFlagDivineBody); p.Damage <= 0 || hp == 0 || divine {
		w.stats(map[constant.Stat]int32{constant.StatHP: hp}, true)
		return
	}
	damage := p.Damage
	if pg, _ := w.me.Buff(constant.BuffFlagPowerguard); p.Type == constant.IncomingHitCollide && pg > 0 && p.Reflect > 0 {
		damage -= min(damage*pg/100, damage)
	}
	var deadly bool
	var burn int32
	if i, ok := p.Type.MobAttackIndex(); ok {
		if model := w.wz.Monsters[p.MobID]; model != nil {
			if attack := model.Attack(i); attack != nil {
				deadly, burn = attack.DeadlyAttack, int32(attack.MpBurn)
			}
		}
	}
	_, infinity := w.me.Buff(constant.BuffFlagInfinity)
	guard, _ := w.me.Buff(constant.BuffFlagMagicGuard)
	switch {
	case deadly:
		if !infinity || guard <= 0 {
			mp = min(mp, 1)
		}
		hp = min(hp, 1)
	case guard > 0:
		mpLoss := damage*guard/100 + burn
		hpLoss := damage - mpLoss
		switch {
		case infinity:
			mpLoss = 0
		case mpLoss > mp:
			mpLoss, hpLoss = mp, damage-mp+burn
		}
		hp, mp = hp-max(hpLoss, 0), mp-mpLoss
	default:
		hp, mp = hp-damage, mp-burn
	}
	hp, mp = max(hp, 0), max(mp, 0)
	w.stats(map[constant.Stat]int32{constant.StatHP: hp, constant.StatMP: mp}, false)
	if hp == 0 {
		w.died = true
	}
}

// useItem drinks the potion in slot: its HP and MP, flat and in percent of the most (wz ActiveEffect).
func (w *World) useItem(p *request.UseItem) {
	held, ok := w.me.Items[constant.InventoryTypeConsume][int16(p.Slot)]
	if !ok || held.ItemID != p.ItemID {
		w.stats(nil, true)
		return
	}
	model, ok := w.wz.Items[p.ItemID].(*wz.Consume)
	if !ok {
		w.stats(nil, true)
		return
	}
	w.useUp(constant.InventoryTypeConsume, int16(p.Slot), 1)
	// A potion that buffs puts its stats on the character for its time, under the item's id negated, as the server does.
	if len(model.BuffValues) > 0 && model.BuffDuration > 0 {
		entries := make([]dto.BuffEntry, 0, len(model.BuffValues))
		flags := make([]constant.BuffFlag, 0, len(model.BuffValues))
		for flag, value := range model.BuffValues {
			entries = append(entries, dto.BuffEntry{Buff: flag, Value: value})
			flags = append(flags, flag)
		}
		w.send(&response.UpdateSelfBuff{BuffID: -int32(p.ItemID), Duration: model.BuffDuration, Buffs: entries})
		w.casts[p.ItemID]++
		n := w.casts[p.ItemID]
		w.At(w.now.Add(model.BuffDuration), func() {
			if w.casts[p.ItemID] == n {
				w.send(&response.CancelSelfBuff{Buffs: flags})
			}
		})
	}
	effect := model.ActiveEffect
	hp := int32(w.me.HP) + int32(effect.HP) + int32(w.me.MaxHP)*int32(effect.HPRate)/100
	mp := int32(w.me.MP) + int32(effect.MP) + int32(w.me.MaxMP)*int32(effect.MPRate)/100
	w.stats(map[constant.Stat]int32{constant.StatHP: min(hp, int32(w.me.MaxHP)), constant.StatMP: min(mp, int32(w.me.MaxMP))}, true)
}

// heal is the HP and MP the bot's client recovers standing.
func (w *World) heal(p *request.HealOverTime) {
	changed := map[constant.Stat]int32{}
	if p.HealHP > 0 {
		changed[constant.StatHP] = min(int32(w.me.HP)+int32(p.HealHP), int32(w.me.MaxHP))
	}
	if p.HealMP > 0 {
		changed[constant.StatMP] = min(int32(w.me.MP)+int32(p.HealMP), int32(w.me.MaxMP))
	}
	if len(changed) > 0 {
		w.stats(changed, false)
	}
}

// loot picks up a drop into the bag, or its meso.
func (w *World) loot(p *request.ItemLoot) {
	dr, ok := w.here.drops[p.OID]
	if !ok {
		w.stats(nil, true)
		return
	}
	w.pickUp(dr, constant.RemoveItemTypeAnimated)
}

// pickUp gives the character the drop, taken as mode shows.
func (w *World) pickUp(dr *drop, mode constant.RemoveItemType) {
	if dr.itemID == 0 {
		w.meso(dr.meso)
		w.haul.Looted += int64(dr.meso)
		w.send(&response.ShowMesoGain{Count: dr.meso, Mode: constant.ShowMesoGainTypeStatus})
	} else if !w.give(dr.itemID, dr.count, true) {
		w.stats(nil, true)
		return
	} else {
		w.haul.Looted += int64(w.wz.Items[dr.itemID].SellPrice(dr.count))
	}
	w.haul.Taken++
	delete(w.here.drops, dr.oid)
	w.send(&response.RemoveItem{Mode: mode, OID: dr.oid, CharacterId: w.me.CharID})
	w.stats(nil, true)
}

// cast spends the skill's MP and gives the buff the recorded run got from it, until its time ends.
func (w *World) cast(p *request.ActiveSkill) {
	data := w.levelData(p.SkillID)
	if !w.use(p.SkillID, data) {
		w.stats(nil, true)
		return
	}
	w.ambushAt(p.SkillID, data)
	called, summons := w.rec.summons[p.SkillID]
	if summons && data != nil {
		w.call(called, data.Time)
	}
	buff, ok := w.buffOf(p.SkillID)
	if !ok {
		if data != nil && data.Time > 0 && !summons {
			w.uncast[p.SkillID]++
		}
		w.stats(nil, true)
		return
	}
	w.send(&response.UpdateSelfBuff{BuffID: int32(p.SkillID), Duration: buff.duration, Buffs: buff.entries})
	w.castAt[p.SkillID] = w.now
	w.casts[p.SkillID]++
	n := w.casts[p.SkillID]
	w.At(w.now.Add(buff.duration), func() {
		if w.casts[p.SkillID] == n {
			w.cancel(p.SkillID)
		}
	})
	w.stats(nil, true)
}

// charges are the weapon charges, which give the same buff for their time, each its own element.
var charges = []constant.SkillID{
	constant.SkillFireChargeSword, constant.SkillFireChargeBw, constant.SkillIceChargeSword, constant.SkillBlizzardChargeBw,
	constant.SkillThunderChargeSword, constant.SkillLightningChargeBw, constant.SkillHolyChargeSword,
	constant.SkillDivineChargeMace, constant.SkillLightningCharge, constant.SkillRadiantCharge,
}

// buffOf is the buff a cast of the skill gives: the stats the recording got from it, for the time of the level the
// character has now and with the values of that level where its data gives them, as a level gained since the
// recording raises them. A weapon charge the recording never cast gives that of another charge it cast, for the time
// of its own level.
func (w *World) buffOf(skill uint32) (castBuff, bool) {
	data := w.levelData(skill)
	if buff, ok := w.rec.buffs[skill]; ok {
		if data == nil {
			return buff, true
		}
		now := castBuff{duration: buff.duration, entries: slices.Clone(buff.entries)}
		if data.Time > 0 {
			now.duration = data.Time
		}
		stats := data.StatBuffs()
		for i, e := range now.entries {
			if v, ok := stats[e.Buff]; ok {
				now.entries[i].Value = v
			}
		}
		return now, true
	}
	if data == nil || !slices.Contains(charges, constant.SkillID(skill)) {
		return castBuff{}, false
	}
	for _, other := range charges {
		if buff, ok := w.rec.buffs[uint32(other)]; ok {
			return castBuff{duration: data.Time, entries: buff.entries}, true
		}
	}
	return castBuff{}, false
}

// cancel takes off the buff of a skill.
func (w *World) cancel(skill uint32) {
	buff, ok := w.buffOf(skill)
	if !ok {
		return
	}
	w.casts[skill]++
	delete(w.castAt, skill)
	flags := make([]constant.BuffFlag, 0, len(buff.entries))
	for _, e := range buff.entries {
		flags = append(flags, e.Buff)
	}
	w.send(&response.CancelSelfBuff{Buffs: flags})
}

// command answers the admin commands a load bot sends: the map command moves it.
func (w *World) command(message string) {
	if to, ok := strings.CutPrefix(message, "/맵이동 "); ok {
		if id, err := strconv.ParseUint(strings.TrimSpace(to), 10, 32); err == nil {
			w.warp(uint32(id), 0)
		}
		return
	}
	w.unanswered["command "+strings.Fields(message)[0]]++
}

// leave takes the character through the portal it names to the one it leads to (services/game Character.EnterPortal); a
// portal with a script goes unanswered.
func (w *World) leave(p *request.Warp) {
	for _, from := range w.here.wz.Portals {
		if from.Name != p.PortalName || from.ScriptName != "" {
			continue
		}
		if to := w.wz.Maps[uint32(from.TargetMapId)]; to != nil {
			spawn := uint8(0)
			for id, at := range to.Portals {
				if at.Name == from.Target {
					spawn = id
				}
			}
			w.warp(uint32(from.TargetMapId), spawn)
			return
		}
	}
	w.unanswered["Warp "+p.PortalName]++
}

// warp moves the character to map id, at portal spawn.
func (w *World) warp(id uint32, spawn uint8) {
	if w.wz.Maps[id] == nil {
		return
	}
	f := w.field(id)
	w.here = f
	w.send(&response.Warp{Character: &dto.Character{Map: id, SpawnPoint: spawn, Hp: w.me.HP}, FieldKey: w.me.FieldKey + 1})
	f.enter()
	w.showPet()
	w.follow()
}

// openShop opens the shop of the NPC the bot clicked.
func (w *World) openShop(oid uint32) {
	for _, n := range w.here.npcs {
		if n.OID != oid {
			continue
		}
		shop := w.wz.Shops[n.NpcId]
		if shop == nil {
			w.unanswered["npc talk"]++
			return
		}
		items := make(map[uint32]wz.Item, len(shop.Items))
		for _, it := range shop.Items {
			items[it.ItemID] = w.wz.Items[it.ItemID]
		}
		w.shop = shop
		w.send(&response.OpenNpcShop{ShopID: int32(n.NpcId), Shop: shop, Items: items})
		return
	}
}

// trade buys, sells, or recharges in the open shop (services/game Dialog.Buy, Sell, Recharge).
func (w *World) trade(p *request.NpcShop) {
	if w.shop == nil {
		return
	}
	switch tx := p.Transaction.(type) {
	case *request.BuyTransaction:
		it := w.shop.Find(tx.ItemID)
		model := w.wz.Items[tx.ItemID]
		if it == nil || it.Price <= 0 || model == nil || tx.Quantity == 0 {
			return
		}
		price, count := it.Price*int(tx.Quantity), tx.Quantity
		if model.GetTraits()&constant.ItemTraitRechargeable != 0 {
			price, count = it.Price, w.capacity(model)
		}
		if price > int(w.me.Meso) || !w.give(tx.ItemID, count, false) {
			return
		}
		w.meso(-int32(price))
		w.paid[tx.ItemID] = it.Price
		w.send(&response.ConfirmShopTransaction{Code: constant.ShopTransactionBuyOK})
	case *request.SellTransaction:
		model := w.wz.Items[tx.ItemID]
		if model == nil {
			return
		}
		kind := model.GetInventoryType()
		held, ok := w.me.Items[kind][tx.Slot]
		if !ok || held.ItemID != tx.ItemID {
			return
		}
		count := tx.Quantity
		if count == constant.ShopUnspecifiedQuantity || count == 0 {
			count = 1
		}
		count = min(count, held.Count)
		meso := model.SellPrice(count)
		if meso <= 0 || !w.spend(kind, tx.Slot, count) {
			return
		}
		w.meso(int32(meso))
		w.send(&response.ConfirmShopTransaction{Code: constant.ShopTransactionUpdateOK})
	case *request.RechargeTransaction:
		held, ok := w.me.Items[constant.InventoryTypeConsume][tx.Slot]
		if !ok {
			return
		}
		model, ok := w.wz.Items[held.ItemID].(*wz.Consume)
		if !ok || model.GetTraits()&constant.ItemTraitRechargeable == 0 {
			return
		}
		capacity := w.capacity(model)
		if held.Count >= capacity {
			return
		}
		price := int32(model.RechargePrice(capacity - held.Count))
		if price > w.me.Meso {
			return
		}
		w.meso(-price)
		w.send(&response.UpdateInventorySlot{InventoryType: constant.InventoryTypeConsume, Slot: tx.Slot, Item: item(model, capacity)})
		w.send(&response.ConfirmShopTransaction{Code: constant.ShopTransactionUpdateOK})
	default:
		w.shop = nil
	}
}

// raiseStat puts an ability point in a stat.
func (w *World) raiseStat(stat constant.Stat) {
	if w.me.AP == 0 {
		w.stats(nil, true)
		return
	}
	var value int32
	switch stat {
	case constant.StatStr:
		value = int32(w.me.Str)
	case constant.StatDex:
		value = int32(w.me.Dex)
	case constant.StatInt:
		value = int32(w.me.Int)
	case constant.StatLuk:
		value = int32(w.me.Luk)
	default:
		w.stats(nil, true)
		return
	}
	w.stats(map[constant.Stat]int32{stat: value + 1, constant.StatAvailableAP: int32(w.me.AP) - 1}, true)
}

// raiseSkill puts a skill point in a skill.
func (w *World) raiseSkill(skill uint32) {
	if w.me.SP == 0 {
		w.stats(nil, true)
		return
	}
	level := w.me.Skills[skill] + 1
	w.send(&response.UpdateSkills{UnlockAction: true, SkillID: skill, Level: level, MasterLevel: w.me.Masters[skill]})
	w.stats(map[constant.Stat]int32{constant.StatAvailableSP: int32(w.me.SP) - 1}, false)
}

// gainExp adds exp and raises the level each time it fills one (services/game Character.AddExp, tryLevelUp); a level
// grows the HP and MP as the recorded run's levels did.
func (w *World) gainExp(exp uint64) {
	if exp == 0 {
		return
	}
	w.send(&response.GainExp{Gain: uint32(min(exp, 0xFFFFFFFF)), White: true})
	total := uint64(max(w.me.EXP, 0)) + exp
	level := int(w.me.Level)
	for level < 200 && level < len(w.wz.ExpTable) && w.wz.ExpTable[level] > 0 && total >= uint64(w.wz.ExpTable[level]) {
		total -= uint64(w.wz.ExpTable[level])
		level++
	}
	if level == int(w.me.Level) {
		w.stats(map[constant.Stat]int32{constant.StatEXP: int32(min(total, 0x7FFFFFFF))}, false)
		return
	}
	gained := int32(level - int(w.me.Level))
	maxHP := int32(w.me.MaxHP) + gained*w.rec.growHP
	maxMP := int32(w.me.MaxMP) + gained*w.rec.growMP
	w.stats(map[constant.Stat]int32{
		constant.StatLevel: int32(level), constant.StatEXP: int32(min(total, 0x7FFFFFFF)),
		constant.StatMaxHP: maxHP, constant.StatMaxMP: maxMP, constant.StatHP: maxHP, constant.StatMP: maxMP,
		constant.StatAvailableAP: int32(w.me.AP) + 5*gained, constant.StatAvailableSP: int32(w.me.SP) + 3*gained,
	}, false)
}

// use is the gate every skill use passes, active or attack: one whose cooldown still runs is refused, and any other is
// paid for and starts its cooldown, which the bot is told of as it starts and as it ends (services/game Skills.use,
// SkillEntry.StartCooldown). The Battleship's starts only as it sinks, which this world has none of.
func (w *World) use(skill uint32, data *wz.SkillLevelData) bool {
	if data == nil {
		return true
	}
	if w.now.Before(w.cooled[skill]) {
		return false
	}
	w.pay(data)
	if data.Cooldown > 0 && skill != uint32(constant.SkillBattleship) {
		w.cooled[skill] = w.now.Add(data.Cooldown)
		w.send(&response.SkillCooldown{SkillID: skill, RemainingSec: uint32(data.Cooldown.Seconds())})
		w.At(w.cooled[skill], func() { w.send(&response.SkillCooldown{SkillID: skill}) })
	}
	return true
}

// pay takes what a skill at data costs: its MP, which Element Amplification raises by its x% for a spell, Infinity
// waives and Concentrate cuts by its share of the base, and its HP, leaving 1 at least (services/game
// script/skill/hook.lua skill_cost, pay_skill_cost).
func (w *World) pay(data *wz.SkillLevelData) {
	if data == nil {
		return
	}
	changed := make(map[constant.Stat]int32)
	if mp := w.mpCost(data); mp > 0 {
		changed[constant.StatMP] = max(int32(w.me.MP)-int32(mp), 0)
	}
	if data.HPCon > 0 {
		changed[constant.StatHP] = max(int32(w.me.HP)-int32(data.HPCon), 1)
	}
	if len(changed) > 0 {
		w.stats(changed, false)
	}
}

func (w *World) mpCost(data *wz.SkillLevelData) int {
	if data.MPCon <= 0 {
		return 0
	}
	cost := data.MPCon
	if data.MAD > 0 {
		for _, id := range []constant.SkillID{constant.SkillElementAmplification, constant.SkillElementAmplification2210001, constant.SkillElementAmplificationCygnus} {
			if amp := w.levelData(uint32(id)); amp != nil && amp.X > 0 {
				cost = cost * amp.X / 100
				break
			}
		}
	}
	if _, ok := w.me.Buff(constant.BuffFlagInfinity); ok {
		return 0
	}
	if cut, ok := w.me.Buff(constant.BuffFlagConcentrate); ok && cut > 0 {
		cost = max(cost-data.MPCon*int(cut)/100, 0)
	}
	return cost
}

func (w *World) levelData(skill uint32) *wz.SkillLevelData {
	if skill == 0 {
		return nil
	}
	model := w.wz.Skills[skill]
	level := w.me.Skills[skill]
	if model == nil || level <= 0 {
		return nil
	}
	return model.GetLevelData(int(level))
}
