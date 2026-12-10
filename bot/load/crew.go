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

// A party request the server did not answer is sent again after this long.
const partyRetry = 5 * time.Second

// A rally ends on its own after this long, so one member that cannot come does not hold the others.
const rallyLimit = 15 * time.Second

// crew is what the bots of one party share as players share it by talking: who is in, where each one is, the
// ground the leader chose, the maps members found too hard, and a call to gather for party buffs. Each bot actor
// writes only its own mate.
type crew struct {
	mu      sync.Mutex
	size    int
	partyID uint32
	ground  uint32
	hard    map[uint32]int
	mates   map[int]*mate
	rally   *rally
}

type mate struct {
	name     string
	charID   uint32
	mapID    uint32
	pos      types.Point[int16]
	hp       float64
	maxHP    float64
	joined   bool
	invited  time.Time
	ready    bool
	finished bool
	// laps are the mate's forecasts of each piece of each cut of a map (BotActor.zone), the whole map first.
	laps map[uint32][][]lapped
	// healAmount and healSeconds are the mate's best party heal (BotActor.heals).
	healAmount, healSeconds float64
}

// rally is a call to stand near the caster in its map until it casts its party buff.
type rally struct {
	caster int
	mapID  uint32
	pos    types.Point[int16]
	since  time.Time
}

func newCrew(size int) *crew {
	return &crew{size: size, hard: make(map[uint32]int), mates: make(map[int]*mate)}
}

// partyStep plays the party window of the client: the leader creates the party and invites each mate once it is
// in the game; a mate accepts the invite it gets.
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

// mayLoot reports whether the server lets the bot pick up drop d: its own, or a party drop a mate's kill left
// (Map.isDropOwnerInParty).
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

// healAmount is the HP a cast of party heal skill restores to each in its area, 0 for a skill that heals none: the
// server's heal gives each total magic times 3 to 5 times the skill's hp percent, at most what it lacks
// (script/lib/skill.lua get_heal_recovery_amount, script/skill/2301002.lua).
func (a *BotActor) healAmount(skill uint32) float64 {
	d := a.skill(skill)
	if d == nil || d.HP <= 0 || !a.wz.Skills[skill].PartyArea {
		return 0
	}
	return float64(a.stats().mad) * 4 * float64(d.HP) / 100
}

// mends is the HP a cast of party heal skill restores to the bot and the mates in its area, facing either way.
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

// heals is the bot's best party heal: the HP a cast restores to each in its area, and the seconds the cast takes
// with its MP priced at mpTime; 0, 0 for a bot with none.
func (a *BotActor) heals(mpTime float64) (amount, seconds float64) {
	for id := range a.b.Skills {
		hp := a.healAmount(id)
		if hp <= 0 {
			continue
		}
		took := strikeTime(id, a.meanDelay(id, a.stats())).Seconds() + float64(a.skill(id).MP)*mpTime
		if amount == 0 || hp/took > amount/seconds {
			amount, seconds = hp, took
		}
	}
	return amount, seconds
}

// zone is the part of its map the bot hunts with its crew. The map comes apart into from one to as many pieces as
// members (World.pieces), a member to a piece and as many to one as the crew earns more together: each member
// forecasts each piece once a map, the members of a piece earn what their forecasts there sum to, at most all the
// piece refills (BotActor.ceiling), and a healer among them takes the HP of each off its price for the seconds its
// casts take (crew.earns). So a frail caster keeps off a ledge where the mobs' shots keep throwing it off, the strongest
// takes the piece it does best on, and a priest hunts beside the knight whose potions it saves. The bot holds its
// hunting there against its forecast of the piece it takes (ledger.promises).
func (a *BotActor) zone(act *Action) zone {
	c := a.crew
	id := a.b.Map
	splits := make([][]zone, c.size)
	ceilings := make([][]float64, c.size)
	for k := range c.size {
		splits[k] = []zone{nil}
		if k > 0 {
			splits[k] = a.brain.world.pieces(id, k+1)
		}
		for _, z := range splits[k] {
			exp, _ := a.ceiling(id, z)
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
				laps[k] = append(laps[k], a.lap(id, act.HPTime, act.MPTime, z))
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
	a.ledger.promises(id, laps[k][pick[a.member]].pace*a.brain.world.rates.Exp)
	return splits[k][pick[a.member]]
}

// split is how the crew hunts map id: of every way to cut it into from one to as many pieces as members and send each
// member to one, every piece held, the one the members earn the most a second in, the fewest pieces first of those that
// tie. It gives the index of the cut, pieces less one, and the piece of each member. ceilings are what each piece of
// each cut refills a second. A member that has not forecast the map yet earns nothing anywhere, so until all have, the
// others decide.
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

// earns is what the members in hunting piece p of cut k of map id earn a second together, by their forecasts as split
// took them (members): each its forecast there, or,
// where it does more, with one healer among them healing them all. The healer casts as often as the one that loses HP
// fastest needs and hunts for the rest of its time, and each healed earns as fast as its HP cost nothing
// (lapped.hpPrice). The members kill at most what the piece refills (ceiling): past that, they share it.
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

// partyTable is the party as the brain sees it: whether this bot leads, the shared ground, each mate, and a rally.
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
	hard := L.NewTable()
	for mapID, n := range c.hard {
		hard.RawSetInt(int(mapID), lua.LNumber(n))
	}
	t.RawSetString("hard", hard)
	t.RawSetString("joined", lua.LBool(c.mates[a.member] != nil && c.mates[a.member].joined))
	mates := L.NewTable()
	for i, m := range c.mates {
		if i == a.member {
			continue
		}
		row := L.NewTable()
		row.RawSetString("index", lua.LNumber(i))
		row.RawSetString("map", lua.LNumber(m.mapID))
		row.RawSetString("x", lua.LNumber(m.pos.X))
		row.RawSetString("y", lua.LNumber(m.pos.Y))
		row.RawSetString("hp", lua.LNumber(m.hp))
		row.RawSetString("joined", lua.LBool(m.joined))
		mates.Append(row)
	}
	t.RawSetString("mates", mates)
	if r := c.rally; r != nil && a.now.Sub(r.since) < rallyLimit {
		rt := L.NewTable()
		rt.RawSetString("map", lua.LNumber(r.mapID))
		rt.RawSetString("x", lua.LNumber(r.pos.X))
		rt.RawSetString("y", lua.LNumber(r.pos.Y))
		rt.RawSetString("mine", lua.LBool(r.caster == a.member))
		rt.RawSetString("age", lua.LNumber(a.now.Sub(r.since).Seconds()))
		t.RawSetString("rally", rt)
	}
	return t
}

// partyCalls are what the brain may tell its party: the ground to hunt, a map found too hard, and a call to gather
// or its end.
func (a *BotActor) partyCalls(L *lua.LState) {
	L.SetGlobal("tell_hard", L.NewFunction(func(L *lua.LState) int {
		if a.crew != nil {
			a.crew.mu.Lock()
			a.crew.hard[uint32(L.CheckInt(1))]++
			a.crew.mu.Unlock()
		}
		return 0
	}))
	L.SetGlobal("lead_to", L.NewFunction(func(L *lua.LState) int {
		if a.crew != nil {
			a.crew.mu.Lock()
			a.crew.ground = uint32(L.CheckInt(1))
			a.crew.mu.Unlock()
		}
		return 0
	}))
	L.SetGlobal("call_rally", L.NewFunction(func(L *lua.LState) int {
		if a.crew == nil {
			return 0
		}
		me, _ := a.b.Position(a.wz)
		a.crew.mu.Lock()
		if a.crew.rally == nil || a.now.Sub(a.crew.rally.since) >= rallyLimit {
			a.crew.rally = &rally{caster: a.member, mapID: a.b.Map, pos: me, since: a.now}
		}
		a.crew.mu.Unlock()
		return 0
	}))
	L.SetGlobal("end_rally", L.NewFunction(func(L *lua.LState) int {
		if a.crew == nil {
			return 0
		}
		a.crew.mu.Lock()
		if a.crew.rally != nil && a.crew.rally.caster == a.member {
			a.crew.rally = nil
		}
		a.crew.mu.Unlock()
		return 0
	}))
}
