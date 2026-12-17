package load

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/boyism80/fm/protocol/dto"
	"github.com/boyism80/fm/types"
)

// studyMob is a mob the character struck: what it is, how many attacks hit it for how much, the HP bar the server
// last showed for it, and how it ended.
type studyMob struct {
	oid, mobID uint32
	mapID      uint32
	visit      int
	maxHP      int64
	damage     int64
	attacks    int
	first      time.Time
	last       time.Time
	hpBar      int
	died       time.Time
	killed     bool
}

// studyTarget is a mob an attack hit: the damage, the HP the character's own hits had left it before, and where its
// moves had it when the attack was sent. A mob the server had already taken off the map (gone) has no mob: the client
// still swung at it, and the hit counts for nothing.
type studyTarget struct {
	oid      uint32
	gone     bool
	mob      *studyMob
	damage   int64
	hpBefore int64
	// bar is the HP bar the server last showed for the mob before the attack, in percent; -1 before the first.
	bar   int
	pos   types.Point[int16]
	known bool
}

// studyMobKey names a mob of one stay on a map: object ids are given again on the next map.
type studyMobKey struct {
	visit int
	oid   uint32
}

// mobSeen puts a mob on its track where the server showed it.
func (s *tapeStudy) mobSeen(at time.Time, oid uint32, pos types.Vector2[int16]) {
	k := studyMobKey{s.visit, oid}
	s.mobTracks[k] = append(s.mobTracks[k], studyPoint{at: at, mapID: s.me.Map, pos: types.Point[int16]{X: pos.X, Y: pos.Y}})
}

// mobMoved puts a mob's path on its track. The paths the server relays and those a game client sends for the mobs it
// controls end when they come; a load bot sends the paths of its mobs ahead and plays them in turn, as its own.
func (s *tapeStudy) mobMoved(at time.Time, oid uint32, sent bool, fragments []dto.MoveFragment) {
	k := studyMobKey{s.visit, oid}
	var total time.Duration
	for _, f := range fragments {
		total += fragmentDuration(f)
	}
	from := at.Add(-total)
	if sent && s.ahead {
		from = at
		if s.mobPlayed[k].After(at) {
			from = s.mobPlayed[k]
		}
	}
	for _, f := range fragments {
		from = from.Add(fragmentDuration(f))
		if p, ok := fragmentPosition(f); ok {
			s.mobTracks[k] = append(s.mobTracks[k], studyPoint{at: from, mapID: s.me.Map, pos: p})
		}
	}
	s.mobPlayed[k] = from
}

// mobPosition is where a mob's track had it at a time: its last point by then, or its first if none came before.
func (s *tapeStudy) mobPosition(k studyMobKey, at time.Time) (types.Point[int16], bool) {
	track := s.mobTracks[k]
	if len(track) == 0 {
		return types.Point[int16]{}, false
	}
	sort.SliceStable(track, func(i, j int) bool { return track[i].at.Before(track[j].at) })
	i := sort.Search(len(track), func(i int) bool { return track[i].at.After(at) })
	if i == 0 {
		return track[0].pos, true
	}
	return track[i-1].pos, true
}

// strike books a hit of an attack on a mob.
func (s *tapeStudy) strike(at time.Time, pair dto.AttackPair) studyTarget {
	var damage int64
	for _, d := range pair.DamagePairs {
		damage += int64(d.Damage)
	}
	live, ok := s.me.Mobs[pair.OID]
	if !ok {
		s.ground(s.me.Map).goneHits++
		return studyTarget{oid: pair.OID, gone: true, damage: damage}
	}
	m := s.mobs[pair.OID]
	if m == nil {
		m = &studyMob{oid: pair.OID, mobID: live.MobId, mapID: s.me.Map, visit: s.visit, first: at, hpBar: -1}
		if model := s.wz.Monsters[m.mobID]; model != nil {
			m.maxHP = int64(model.MaxHP)
		}
		s.mobs[pair.OID] = m
		s.engaged = append(s.engaged, m)
	}
	t := studyTarget{oid: pair.OID, mob: m, damage: damage, hpBefore: max(0, m.maxHP-m.damage), bar: m.hpBar}
	m.damage += damage
	m.attacks++
	m.last = at
	return t
}

// mobDied ends a mob the character struck, as its kill or not, and how the server took it off (animation: 0 it
// vanished, 1 it was killed).
func (s *tapeStudy) mobDied(at time.Time, oid uint32, killed bool, animation int) {
	m := s.mobs[oid]
	if m == nil {
		return
	}
	m.died, m.killed = at, killed
	delete(s.mobs, oid)
	if !killed {
		s.event(at, "mob %d#%d off the map (animation %d), not the character's kill (last hit %.1fs before)", m.mobID, oid, animation, at.Sub(m.last).Seconds())
	}
}

// leaveMobs ends the stay on a map: the mobs struck there that still live are left behind.
func (s *tapeStudy) leaveMobs() {
	s.mobs = make(map[uint32]*studyMob)
	s.visit++
	s.floor = nil
}

// stand puts the character on the floor under p, and returns that floor when it is another than the one it stood on
// before, nil otherwise.
func (s *tapeStudy) stand(p types.Point[int16]) *lane {
	m := s.wz.Maps[s.me.Map]
	if m == nil {
		return nil
	}
	floor := lanes.find(m, p)
	if floor == nil || floor == s.floor {
		return nil
	}
	s.floor = floor
	return floor
}

// floorMobs tells the mobs that give exp on a floor at a time, where their tracks had them, against all of the map's:
// a recording of a player's hunt then shows how full a floor is when the player goes to it, not only the mobs struck
// there.
func (s *tapeStudy) floorMobs(at time.Time, floor *lane) string {
	m := s.wz.Maps[s.me.Map]
	on, all := 0, 0
	var points []string
	for _, oid := range slices.Sorted(maps.Keys(s.me.Mobs)) {
		mob := s.me.Mobs[oid]
		if model := s.wz.Monsters[mob.MobId]; model == nil || model.EXP == 0 {
			continue
		}
		all++
		pos, ok := s.mobPosition(studyMobKey{s.visit, oid}, at)
		if !ok {
			pos = mob.Position
		}
		if lanes.find(m, pos) != floor {
			continue
		}
		on++
		points = append(points, fmt.Sprintf("%d#%d (%d,%d)", mob.MobId, oid, pos.X, pos.Y))
	}
	return fmt.Sprintf("%.0f..%.0f mobs %d of %d | %s", floor.left, floor.right, on, all, strings.Join(points, "; "))
}

// placeTargets puts each mob an attack hit where its track had it, and counts the attacks that turned from mobs the
// one before hit while those still lived.
func (s *tapeStudy) placeTargets() {
	var last *studyAttack
	for _, a := range s.attacks {
		for i := range a.targets {
			t := &a.targets[i]
			if !t.gone {
				t.pos, t.known = s.mobPosition(studyMobKey{t.mob.visit, t.mob.oid}, a.at)
			}
		}
		if last != nil && last.mapID == a.mapID && len(a.targets) > 0 {
			lived, kept := false, false
			for _, p := range last.targets {
				if p.gone {
					continue
				}
				if p.mob.died.IsZero() || p.mob.died.After(a.at) {
					lived = true
				}
				if slices.ContainsFunc(a.targets, func(t studyTarget) bool { return t.mob == p.mob }) {
					kept = true
				}
			}
			if lived && !kept {
				a.switched = true
				s.ground(a.mapID).switches++
			}
		}
		if len(a.targets) > 0 {
			last = a
		}
	}
}

// targetsText is the timeline's account of the mobs an attack hit: each mob as id#object, where it was and how far from
// the character, its HP before and after by the character's hits, and the damage.
func (s *tapeStudy) targetsText(a *studyAttack, me types.Point[int16], placed bool) string {
	parts := make([]string, 0, len(a.targets))
	for _, t := range a.targets {
		if t.gone {
			parts = append(parts, fmt.Sprintf("#%d gone dmg %d", t.oid, t.damage))
			continue
		}
		part := fmt.Sprintf("%d#%d", t.mob.mobID, t.mob.oid)
		if t.known {
			part += fmt.Sprintf(" (%d,%d)", t.pos.X, t.pos.Y)
			if placed {
				part += fmt.Sprintf(" dx %d dy %d", t.pos.X-me.X, t.pos.Y-me.Y)
			}
		}
		if t.mob.maxHP > 0 {
			after := max(0, t.hpBefore-t.damage)
			part += fmt.Sprintf(" hp %d%%->%d%%", 100*t.hpBefore/t.mob.maxHP, 100*after/t.mob.maxHP)
		}
		if t.bar >= 0 {
			part += fmt.Sprintf(" bar %d%%", t.bar)
		}
		part += fmt.Sprintf(" dmg %d", t.damage)
		if t.damage >= t.hpBefore && t.mob.maxHP > 0 {
			part += " lethal"
		}
		parts = append(parts, part)
	}
	text := strings.Join(parts, "; ")
	if a.switched {
		text = "SWITCH " + text
	}
	return text
}

// writeMobs writes how the character dealt with the mobs it struck on a map: how many it killed, how many it left
// alive or to others, how many attacks and seconds a kill took, what HP the ones it left had, the damage past the HP
// it needed, the turns away from living mobs, and how far its targets stood.
func (s *tapeStudy) writeMobs(out io.Writer, mapID uint32) {
	var engaged, killed, others, left int
	var killAttacks int
	var killTimes []float64
	var leftHP, leftHit int64
	for _, m := range s.engaged {
		if m.mapID != mapID {
			continue
		}
		engaged++
		switch {
		case m.killed:
			killed++
			killAttacks += m.attacks
			killTimes = append(killTimes, m.died.Sub(m.first).Seconds())
		case !m.died.IsZero():
			others++
		default:
			left++
			leftHit += int64(m.attacks)
			if m.maxHP > 0 {
				leftHP += 100 * max(0, m.maxHP-m.damage) / m.maxHP
			}
		}
	}
	if engaged == 0 {
		return
	}
	var damage, over, dist, placed int64
	for _, a := range s.attacks {
		if a.mapID != mapID {
			continue
		}
		me, ok := s.position(a.at, a.mapID)
		for _, t := range a.targets {
			damage += t.damage
			if t.gone {
				continue
			}
			if t.mob.maxHP > 0 && t.damage > t.hpBefore {
				over += t.damage - t.hpBefore
			}
			if ok && t.known {
				dist += int64(abs16(t.pos.X - me.X))
				placed++
			}
		}
	}
	sort.Float64s(killTimes)
	median, perKill := 0.0, 0.0
	if killed > 0 {
		median = killTimes[killed/2]
		perKill = float64(killAttacks) / float64(killed)
	}
	leftAvg, leftHits, overPct, dx := 0.0, 0.0, 0.0, 0.0
	if left > 0 {
		leftAvg, leftHits = float64(leftHP)/float64(left), float64(leftHit)/float64(left)
	}
	if damage > 0 {
		overPct = 100 * float64(over) / float64(damage)
	}
	if placed > 0 {
		dx = float64(dist) / float64(placed)
	}
	fmt.Fprintf(out, "  mobs struck=%d killed=%d off-uncredited=%d left-alive=%d attacks/kill=%.2f kill-seconds-median=%.1f left-hp=%.0f%% left-hits=%.1f overkill=%.0f%% gone-hits=%d switches=%d target-dx=%.0f\n",
		engaged, killed, others, left, perKill, median, leftAvg, leftHits, overPct, s.ground(mapID).goneHits, s.ground(mapID).switches, dx)
}

func abs16(v int16) int16 {
	if v < 0 {
		return -v
	}
	return v
}
