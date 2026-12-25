package load

import (
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/maple/constant"
	pconst "github.com/boyism80/fm/protocol/constant"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/types"
	lua "github.com/yuin/gopher-lua"
)

const partyRetry = 5 * time.Second

// crew is what the bots of one party share as players share it by talking: who is in, where each one is, the
// ground the leader chose, and the hunting their deaths on each ground cost. Each bot actor
// writes only its own mate.
type crew struct {
	mu      sync.Mutex
	size    int
	partyID uint32
	ground  uint32
	lost    map[uint32]loss
	mates   map[int]*mate
}

type mate struct {
	name                    string
	charID                  uint32
	mapID                   uint32
	pos                     types.Point[int16]
	hp                      float64
	maxHP                   float64
	joined                  bool
	invited                 time.Time
	ready                   bool
	finished                bool
	laps                    map[uint32][][]lapped
	healAmount, healSeconds float64
}

func newCrew(size int) *crew {
	return &crew{size: size, mates: make(map[int]*mate)}
}

type partyStep struct {
	created time.Time
}

func (a *BotActor) publish() {
	c := a.crew
	if c == nil {
		return
	}
	me, _ := a.b.Position(a.wz)
	c.mu.Lock()
	defer c.mu.Unlock()
	m := c.mates[a.member]
	if m == nil {
		m = &mate{name: a.b.Name}
		c.mates[a.member] = m
	}
	m.charID, m.mapID, m.pos, m.ready, m.maxHP = a.b.CharID, a.b.Map, me, a.ready, float64(a.b.MaxHP)
	if a.b.MaxHP > 0 {
		m.hp = float64(a.b.HP) / float64(a.b.MaxHP)
	}
}

func (c *crew) symbol() float64 {
	if c == nil || c.size < 2 {
		return 1.0 / 3
	}
	return 1
}

func (a *BotActor) mates() map[string]bool {
	names := map[string]bool{a.b.Name: true}
	if c := a.crew; c != nil {
		c.mu.Lock()
		defer c.mu.Unlock()
		for _, m := range c.mates {
			names[m.name] = true
		}
	}
	return names
}

func (a *BotActor) mayLoot(d bot.Drop) bool {
	if d.Owner == a.b.CharID {
		return true
	}
	c := a.crew
	if c == nil || d.Type != constant.DropTypeParty {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range c.mates {
		if m.charID == d.Owner && m.joined {
			return true
		}
	}
	return false
}

func (a *BotActor) healAmount(skill uint32) float64 {
	d := a.skill(skill)
	if d == nil || d.HP <= 0 || !a.wz.Skills[skill].PartyArea {
		return 0
	}
	return float64(a.stats().mad) * 4 * float64(d.HP) / 100
}

func (a *BotActor) mends(skill uint32) float64 {
	amount := a.healAmount(skill)
	if amount <= 0 {
		return 0
	}
	sum := math.Min(amount, float64(a.b.MaxHP)-float64(a.b.HP))
	c := a.crew
	if c == nil {
		return sum
	}
	d := a.skill(skill)
	me, _ := a.b.Position(a.wz)
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, m := range c.mates {
		if i == a.member || m.mapID != a.b.Map {
			continue
		}
		at := types.Point[int32]{X: int32(m.pos.X), Y: int32(m.pos.Y)}
		if d.Area(int32(me.X), int32(me.Y), true).ContainsPoint(at) || d.Area(int32(me.X), int32(me.Y), false).ContainsPoint(at) {
			sum += math.Min(amount, m.maxHP*(1-m.hp))
		}
	}
	return sum
}

func (a *BotActor) heals(mp float64) (amount, seconds float64) {
	for id := range a.b.Skills {
		hp := a.healAmount(id)
		if hp <= 0 {
			continue
		}
		took := strikeTime(id, a.meanDelay(id, a.stats())).Seconds() + float64(a.skill(id).MP)*mp
		if amount == 0 || hp/took > amount/seconds {
			amount, seconds = hp, took
		}
	}
	return amount, seconds
}

func (a *BotActor) zone(act *Action) zone {
	c := a.crew
	id := a.b.Map
	hunters := a.hunters(id)
	splits := make([][]zone, c.size)
	ceilings := make([][]float64, c.size)
	for k := range c.size {
		splits[k] = []zone{nil}
		if k > 0 {
			splits[k] = a.brain.world.pieces(id, k+1)
		}
		for _, z := range splits[k] {
			exp, _ := a.ceiling(id, z, hunters)
			ceilings[k] = append(ceilings[k], exp)
		}
	}
	c.mu.Lock()
	m := c.mates[a.member]
	var laps [][]lapped
	if m != nil {
		laps = m.laps[id]
	}
	c.mu.Unlock()
	if m == nil {
		return nil
	}
	if laps == nil {
		laps = make([][]lapped, len(splits))
		for k, pieces := range splits {
			for _, z := range pieces {
				laps[k] = append(laps[k], a.lap(id, prices{hp: act.HPTime, mp: act.MPTime, death: act.DeathTime, hpDrink: act.HPGain, mpDrink: act.MPGain}, act.Boost, z, hunters))
			}
		}
		amount, seconds := a.heals(act.MPTime)
		c.mu.Lock()
		if m.laps == nil {
			m.laps = make(map[uint32][][]lapped)
		}
		m.laps[id] = laps
		m.healAmount, m.healSeconds = amount, seconds
		c.mu.Unlock()
	}

	k, pick := c.split(id, ceilings)
	a.note(fmt.Sprintf("hunts piece %d of %d on %d (crew %v)", pick[a.member]+1, k+1, id, pick))
	whole, piece := laps[0][0], laps[k][pick[a.member]]
	potions := a.potions
	if drinks := whole.hpUse*act.HPTime + whole.mpUse*act.MPTime; drinks > 0 {
		potions *= (piece.hpUse*act.HPTime + piece.mpUse*act.MPTime) / drinks
	}
	a.ledger.promises(id, promise{exp: piece.pace * a.brain.world.rates.Exp, potions: potions})
	return splits[k][pick[a.member]]
}

func (c *crew) split(id uint32, ceilings [][]float64) (int, []int) {
	c.mu.Lock()
	members := make([]mate, c.size)
	for i := range members {
		if m := c.mates[i]; m != nil {
			members[i] = mate{laps: map[uint32][][]lapped{id: m.laps[id]}, healAmount: m.healAmount, healSeconds: m.healSeconds}
		}
	}
	c.mu.Unlock()

	bestK, best, bestSum := 0, make([]int, c.size), -1.0
	pick := make([]int, c.size)
	for k, pieces := range ceilings {
		var try func(i int)
		try = func(i int) {
			if i < c.size {
				for p := range pieces {
					pick[i] = p
					try(i + 1)
				}
				return
			}
			sum := 0.0
			for p, ceiling := range pieces {
				var in []int
				for j, q := range pick {
					if q == p {
						in = append(in, j)
					}
				}
				if len(in) == 0 {
					return
				}
				sum += c.earns(members, id, k, p, in, ceiling)
			}
			if sum > bestSum*(1+1e-9) {
				bestK, bestSum = k, sum
				copy(best, pick)
			}
		}
		try(0)
	}
	return bestK, best
}

func (c *crew) earns(members []mate, id uint32, k, p int, in []int, ceiling float64) float64 {
	lap := func(j int) lapped {
		laps := members[j].laps[id]
		if k >= len(laps) || p >= len(laps[k]) {
			return lapped{}
		}
		return laps[k][p]
	}
	shared := func(rate, pace float64) float64 {
		if pace > ceiling {
			return rate * ceiling / pace
		}
		return rate
	}
	rate, pace, need := 0.0, 0.0, 0.0
	for _, j := range in {
		rate += lap(j).rate
		pace += lap(j).pace
		need = max(need, lap(j).hpUse)
	}
	best := shared(rate, pace)
	for _, h := range in {
		healer := members[h]
		if healer.healAmount <= 0 {
			continue
		}
		busy := need / healer.healAmount * healer.healSeconds
		if busy >= 1 {
			continue
		}
		healed, paced := 0.0, 0.0
		for _, j := range in {
			l := lap(j)
			r, v := l.rate, l.pace
			if r > 0 && l.hpPrice > 0 {
				r = min(1/max(1/r-l.hpPrice, 1e-9), l.pace)
			}
			if j == h {
				r, v = r*(1-busy), v*(1-busy)
			}
			healed += r
			paced += v
		}
		best = max(best, shared(healed, paced))
	}
	return best
}

func (a *BotActor) formParty() {
	c := a.crew
	if c == nil || !a.ready || a.member != 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.partyID == 0 {
		if a.now.Sub(a.party.created) > partyRetry {
			a.party.created = a.now
			_ = a.b.Send(&request.PartyOperation{Operation: pconst.PartyC2SCreate})
		}
		return
	}
	for i, m := range c.mates {
		if i == 0 || m.joined || !m.ready || a.now.Sub(m.invited) < partyRetry {
			continue
		}
		m.invited = a.now
		_ = a.b.Send(&request.PartyOperation{Operation: pconst.PartyC2SInvite, TargetName: m.name})
	}
}

func (a *BotActor) receiveParty(pkt any) {
	c := a.crew
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	switch p := pkt.(type) {
	case *response.PartyCreated:
		c.partyID = p.PartyID
		if m := c.mates[a.member]; m != nil {
			m.joined = true
		}
	case *response.PartyInvite:
		if p.PartyID == c.partyID {
			_ = a.b.Send(&request.PartyOperation{Operation: pconst.PartyC2SAcceptInvite, PartyID: p.PartyID})
		}
	case *response.PartyUpdateJoin:
		for _, m := range c.mates {
			if m.name == p.JoiningCharacterName {
				m.joined = true
			}
		}
	}
}

func (a *BotActor) partyTable(L *lua.LState) lua.LValue {
	c := a.crew
	if c == nil {
		return lua.LNil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	t := L.NewTable()
	t.RawSetString("leader", lua.LBool(a.member == 0))
	t.RawSetString("ground", lua.LNumber(c.ground))
	return t
}

func (a *BotActor) partyCalls(L *lua.LState) {
	L.SetGlobal("lead_to", L.NewFunction(func(L *lua.LState) int {
		if a.crew != nil {
			a.crew.mu.Lock()
			a.crew.ground = uint32(L.CheckInt(1))
			a.crew.mu.Unlock()
		}
		return 0
	}))
}
