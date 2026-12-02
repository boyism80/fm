package load

import (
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

// nextStat keeps the second stat at 4 + level, as the build at setup, and puts the rest on the main stat.
func (a *BotActor) nextStat() (constant.Stat, bool) {
	main, second, _, _ := a.growth()
	stats := map[string]struct {
		stat  constant.Stat
		value uint16
	}{
		"힘":  {constant.StatStr, a.b.Str},
		"덱스": {constant.StatDex, a.b.Dex},
		"인트": {constant.StatInt, a.b.Int},
		"럭":  {constant.StatLuk, a.b.Luk},
	}
	if int(stats[second].value) < 4+int(a.b.Level) {
		return stats[second].stat, true
	}
	return stats[main].stat, true
}

// nextSkill is the first skill of the profile's list the character can still raise: learned up to its master
// level, its required skills met, and of the character's class line.
func (a *BotActor) nextSkill() (uint32, bool) {
	for _, entry := range a.profile.Skills {
		idText, _, _ := strings.Cut(entry, ":")
		id64, err := strconv.ParseUint(idText, 10, 32)
		if err != nil {
			continue
		}
		id := uint32(id64)
		sk := a.wz.Skills[id]
		if sk == nil || !a.classLine(id) {
			continue
		}
		top := sk.MaxLevel
		if sk.MasterLevel > 0 {
			top = sk.MasterLevel
		}
		if int(a.b.Skills[id]) >= top {
			continue
		}
		ready := true
		for req, lv := range sk.RequiredSkills {
			if int(a.b.Skills[req]) < lv {
				ready = false
			}
		}
		if ready {
			return id, true
		}
	}
	return 0, false
}

// classLine reports whether a skill belongs to the character's class or one it advanced from.
func (a *BotActor) classLine(skill uint32) bool {
	owner := int(skill / 10000)
	class := int(a.b.Class)
	return owner == class || owner == class/100*100 || owner == class/10*10 || owner == 0
}
