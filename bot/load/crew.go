package load

import (
	"slices"
	"sync"
	"time"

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
	mapID    uint32
	pos      types.Point[int16]
	hp       float64
	joined   bool
	invited  time.Time
	ready    bool
	finished bool
	// power is the exp a second the mate's last forecast of each ground found it earns there alone.
	power map[uint32]float64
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
	m.mapID, m.pos, m.ready = a.b.Map, me, a.ready
	if a.b.MaxHP > 0 {
		m.hp = float64(a.b.HP) / float64(a.b.MaxHP)
	}
}

// tellPower lets the crew know the exp a second the bot earns hunting ground id alone, by its forecast there.
func (a *BotActor) tellPower(id uint32, rate float64) {
	c := a.crew
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	m := c.mates[a.member]
	if m == nil {
		m = &mate{name: a.b.Name}
		c.mates[a.member] = m
	}
	if m.power == nil {
		m.power = make(map[uint32]float64)
	}
	m.power[id] = rate
}

// powers is the exp a second each member of the crew earns hunting ground id alone, the same for all while one of
// them has not forecast it.
func (c *crew) powers(id uint32) []float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]float64, c.size)
	for i := range out {
		m := c.mates[i]
		if m == nil || m.power[id] <= 0 {
			return slices.Repeat([]float64{1}, c.size)
		}
		out[i] = m.power[id]
	}
	return out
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
