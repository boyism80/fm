package load

import (
	"maps"
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
)

// The client sends one stat or skill point at a time, 500 ms apart, each after the server answered (0x850309, 0x8505FA).
const pointGap = 500 * time.Millisecond

// A mob that dies this soon after the bot hit it counts as the bot's kill.
const killCredit = 5 * time.Second

// progress keeps what the character earns: experience, kills, levels, and the points a player spends on level up.
type progress struct {
	struck map[uint32]time.Time
}

func newProgress() progress {
	return progress{struck: make(map[uint32]time.Time)}
}

// earned compares the character before and after a packet and counts what it gained.
func (a *BotActor) earned(pkt any, level uint8, exp int32) {
	switch p := pkt.(type) {
	case *response.UpdateStats:
		if !a.ready {
			return
		}
		if _, ok := p.Stats[constant.StatEXP]; !ok {
			return
		}
		gained := int64(a.b.EXP) - int64(exp)
		for lv := level; lv < a.b.Level; lv++ {
			if int(lv) < len(a.wz.ExpTable) {
				gained += int64(a.wz.ExpTable[lv])
			}
		}
		if gained > 0 {
			a.metrics.add(&a.metrics.Exp, gained)
			a.ledger.exp += gained
			a.ledger.hunted(a.b.Map, 0, gained)
		}
		// A death takes exp, and the hunting to earn it again, off the ground it came on.
		if rate := a.ledger.promise[a.b.Map].exp; gained < 0 && rate > 0 {
			a.lose(a.b.Map, loss{exp: float64(-gained) / rate})
		}
		if a.b.Level > level {
			a.metrics.add(&a.metrics.LevelUps, int64(a.b.Level-level))
			a.event("levelup")
		}
	case *response.DieMob:
		if at, ok := a.progress.struck[p.OID]; ok && a.now.Sub(at) < killCredit {
			a.metrics.add(&a.metrics.Kills, 1)
			a.ledger.killed(a.b.Map)
		}
		delete(a.progress.struck, p.OID)
	case *response.Warp:
		clear(a.progress.struck)
	}
}

func (a *BotActor) struck(targets []uint32) {
	for _, oid := range targets {
		a.progress.struck[oid] = a.now
	}
}

// spendPoints puts one stat point where the class build wants it, or one skill point where the skill plan puts it,
// as a player does after a level up.
func (a *BotActor) spendPoints() {
	if a.b.AP == 0 && a.b.SP == 0 {
		return
	}
	if a.b.AP > 0 {
		stat, ok := a.nextStat()
		if ok && a.lockExclusive(pointGap) {
			_ = a.b.Send(&request.DistributeAP{Tick: a.tick32(), StatType: uint32(stat)})
		}
		return
	}
	// The plan weighs every raise the class can make, too much to work out on each tick the last point is still on
	// its way.
	if !a.exclusiveFree(pointGap) {
		a.claimed = true
		return
	}
	if skill, ok := a.nextSkill(); ok && a.lockExclusive(pointGap) {
		_ = a.b.Send(&request.DistributeSP{Tick: a.tick32(), SkillID: skill})
	}
}

// nextStat raises the first stat below its floor, the build's second stat or what the worn gear asks for, and puts
// the rest on the main stat.
func (a *BotActor) nextStat() (constant.Stat, bool) {
	main, _, _, _ := a.growth()
	var gear []uint32
	for slot, item := range a.b.Items[constant.InventoryTypeEquipment] {
		if slot < 0 {
			gear = append(gear, item.ItemID)
		}
	}
	floors := a.statFloors(int(a.b.Level), gear)
	values := map[string]uint16{"힘": a.b.Str, "덱스": a.b.Dex, "인트": a.b.Int, "럭": a.b.Luk}
	for _, name := range statNames {
		if name != main && int(values[name]) < floors[name] {
			return statTypes[name], true
		}
	}
	return statTypes[main], true
}

// nextSkill is the skill the plan puts the next point in, from the skills the character has.
func (a *BotActor) nextSkill() (uint32, bool) {
	class := constant.ClassType(a.b.Class)
	plan := skillPlan{
		wz: a.wz, class: class, level: int(a.b.Level), until: len(a.wz.ExpTable), weapons: []int{a.stats().weaponType},
		levels: make(map[uint32]int), masters: make(map[uint32]int), casts: a.brain.casts, times: a.pointTimes(class, int(a.b.Level)),
		symbol: a.crew.symbol(), order: a.order(),
	}
	for id, level := range a.b.Skills {
		plan.levels[id] = int(level)
	}
	for id, master := range a.b.Masters {
		plan.masters[id] = int(master)
	}
	return plan.next()
}

// pointTimes is what a point of HP and of MP costs the bot of class at the level: what its last hunt paid once it
// hunted, before that what the bots of its class paid (lore), and where none did a bar's worth of potions for as much
// as the class has (huntRefill).
func (a *BotActor) pointTimes(class constant.ClassType, level int) pointTimes {
	if a.pointPaid != nil {
		return *a.pointPaid
	}
	if t, ok := a.brain.world.lore.pointTimes(class, level); ok {
		return t
	}
	line := lineOf(int(class))
	return pointTimes{hp: huntRefill / float64(line.hp*level), mp: huntRefill / float64(line.mp*level)}
}

// expUntil is the exp of mobs the bot has to kill to reach the level, the world giving its rate of it.
func (a *BotActor) expUntil(level int) float64 {
	need := -float64(a.b.EXP)
	for lv := int(a.b.Level); lv < min(level, len(a.wz.ExpTable)); lv++ {
		need += float64(a.wz.ExpTable[lv])
	}
	return max(need, 0) / a.brain.world.rates.Exp
}

// matured is the character as it will be at the level, in the gear it wears: each level gives it 5 AP and 3 SP, put
// where the bot will put them, and the HP and MP of its line (growth) and its growth skills.
func (a *BotActor) matured(level int) *BotActor {
	later, b := *a, *a.b
	later.b, later.measured, later.ranked = &b, nil, nil
	b.Skills = maps.Clone(b.Skills)
	line := lineOf(int(b.Class))
	for int(b.Level) < level {
		b.Level++
		for range 5 {
			stat, _ := later.nextStat()
			switch stat {
			case constant.StatStr:
				b.Str++
			case constant.StatDex:
				b.Dex++
			case constant.StatInt:
				b.Int++
			case constant.StatLuk:
				b.Luk++
			}
		}
		for range 3 {
			skill, ok := later.nextSkill()
			if !ok {
				break
			}
			b.Skills[skill]++
		}
		hp, mp := line.hp, line.mp+int(b.Int)/10
		for id := range b.Skills {
			d := later.skill(id)
			if d == nil {
				continue
			}
			switch traitOf(id).gives {
			case giftHP:
				hp += d.X
			case giftMP:
				mp += 2 * d.X
			}
		}
		b.MaxHP, b.MaxMP = uint16(min(int(b.MaxHP)+hp, maxHPMP)), uint16(min(int(b.MaxMP)+mp, maxHPMP))
		later.measured = nil
	}
	return &later
}
