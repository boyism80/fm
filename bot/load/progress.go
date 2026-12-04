package load

import (
	"slices"
	"strconv"
	"strings"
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
		}
		if a.b.Level > level {
			a.metrics.add(&a.metrics.LevelUps, int64(a.b.Level-level))
			a.event("levelup")
		}
	case *response.DieMob:
		if at, ok := a.progress.struck[p.OID]; ok && a.now.Sub(at) < killCredit {
			a.metrics.add(&a.metrics.Kills, 1)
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

// spendPoints puts one stat point where the class build wants it, or one skill point on the next skill of the
// profile's plan, as a player does after a level up.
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

// nextSkill is the first skill of the profile's list the character can still raise, and once the list is done the
// best of the rest it can learn: the mastery of the weapon it holds, then the attacks it can make, the strongest
// first, then the others.
func (a *BotActor) nextSkill() (uint32, bool) {
	for _, entry := range a.profile.Skills {
		idText, _, _ := strings.Cut(entry, ":")
		id, err := strconv.ParseUint(idText, 10, 32)
		if err == nil && a.raisable(uint32(id)) {
			return uint32(id), true
		}
	}

	weaponType := a.stats().weaponType
	best, bestRank, bestPower := uint32(0), 3, 0.0
	for id, sk := range a.wz.Skills {
		if sk.Beginner || !a.raisable(id) {
			continue
		}
		rank, power := 2, 0.0
		switch {
		case slices.Contains(weaponMastery[weaponType], id):
			rank = 0
		case a.strikes(id):
			rank = 1
			if d := sk.GetLevelData(int(a.b.Skills[id]) + 1); d != nil {
				power = float64(max(d.Damage, d.MAD) * max(d.AttackCount, 1))
			}
		}
		if rank < bestRank || rank == bestRank && (power > bestPower || power == bestPower && id < best) {
			best, bestRank, bestPower = id, rank, power
		}
	}
	return best, best != 0
}

// raisable reports whether the character can put a point in a skill, as the client and server check it: one its
// class can learn and SP buys, below its master level, its required skills met, and not one quests give.
func (a *BotActor) raisable(id uint32) bool {
	sk := a.wz.Skills[id]
	if sk == nil || !sk.Distributable || !sk.LearnableBy(constant.ClassType(a.b.Class)) {
		return false
	}
	level := int(a.b.Skills[id])
	if sk.Invisible && level == 0 && !sk.Beginner && !sk.FourthClass && sk.MaxLevel < 10 {
		return false
	}
	if level >= min(sk.DefaultMasterLevel(), sk.MaxLevel) {
		return false
	}
	for req, lv := range sk.RequiredSkills {
		if int(a.b.Skills[req]) < lv {
			return false
		}
	}
	return true
}
