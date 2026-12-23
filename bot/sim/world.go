// Package sim is a game server a load bot plays against in its own process, at a clock of its own: it keeps the
// field the bot hunts on by the game server's rules, and moves its clock from one event to the next without waiting.
package sim

import (
	"container/heap"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/bot/conn"
	"github.com/boyism80/fm/common/config"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/dto"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/stream"
	"github.com/boyism80/fm/types"
)

// packet is a packet the server sends.
type packet interface {
	Opcode() uint16
	Serialize(writer *stream.StreamWriter) error
}

// World is the server of one bot: its clock, the events due at their times, the character as the bot knows it (me),
// and the fields the bot has been on.
type World struct {
	wz      *wz.Resources
	rates   config.BotRates
	rng     *rand.Rand
	now     time.Time
	seq     uint64
	events  events
	latency time.Duration
	// toBot gives the bot a packet the world sends it.
	toBot func(opcode uint16, body []byte)

	me        *bot.Bot
	rec       *recording
	replaying bool
	fields    map[uint32]*field
	here      *field
	shop      *wz.Shop
	casts     map[uint32]int
	castAt    map[uint32]time.Time
	// cooled is when the cooldown of each skill the bot used ends.
	cooled  map[uint32]time.Time
	debuffs map[constant.DebuffFlag]struct{}
	// summons are the summons out by skill, and summoned how many the character called.
	summons  map[uint32]*response.SpawnSummon
	summoned uint32
	died     bool
	// pet is the pet the character has out as the server shows it, and petAt where its moves left it.
	pet   *dto.ActivePet
	petAt types.Vector2[int16]
	// serials is the last serial the world gave a cash item.
	serials uint64
	// haul is what the hunt brought so far: Looted is the meso the character picked up and its items at the price a shop
	// pays for them, UsedUp what it used of its supplies at the price it last paid a shop for each (paid), and both leave out its shop trades. A potion no shop sells costs what the
	// shops ask for the HP and MP it filled (points).
	haul   Haul
	paid   map[uint32]int
	points wz.PointPrices

	// unanswered counts the packets the bot sent that the world has no answer for, and uncast the buff skills the bot cast
	// that the recorded run never did.
	unanswered map[string]int
	uncast     map[uint32]int
}

// New is a world at clock start whose rolls follow seed, at the server's rates, which answers the bot after latency.
// me holds the character as the bot will know it.
func New(resources *wz.Resources, rates config.BotRates, me *bot.Bot, seed uint64, start time.Time, latency time.Duration) *World {
	return &World{wz: resources, rates: rates, rng: rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)), now: start,
		latency: latency, me: me, fields: make(map[uint32]*field), casts: make(map[uint32]int), summons: make(map[uint32]*response.SpawnSummon), castAt: make(map[uint32]time.Time), cooled: make(map[uint32]time.Time), debuffs: make(map[constant.DebuffFlag]struct{}),
		haul: Haul{Kills: make(map[uint32]int)}, paid: make(map[uint32]int), points: resources.PointPrices(), unanswered: make(map[string]int), uncast: make(map[uint32]int)}
}

// Lessons are the buff and the summon each skill gave in recorded runs, the first of them where several show it. They
// are read once for all the worlds that learn them.
type Lessons struct {
	buffs   map[uint32]castBuff
	summons map[uint32]response.SpawnSummon
}

// ReadLessons reads what the recorded runs at tapes show. scratch makes a bot to follow a recording on.
func ReadLessons(tapes []string, scratch func() (*bot.Bot, error)) (*Lessons, error) {
	l := &Lessons{buffs: make(map[uint32]castBuff), summons: make(map[uint32]response.SpawnSummon)}
	for _, tape := range tapes {
		lines, err := readTape(tape)
		if err != nil {
			return nil, err
		}
		b, err := scratch()
		if err != nil {
			return nil, err
		}
		rec, err := study(lines, b)
		if err != nil {
			return nil, fmt.Errorf("tape %s: %w", tape, err)
		}
		for skill, buff := range rec.buffs {
			if _, ok := l.buffs[skill]; !ok {
				l.buffs[skill] = buff
			}
		}
		for skill, summon := range rec.summons {
			if _, ok := l.summons[skill]; !ok {
				l.summons[skill] = summon
			}
		}
	}
	return l, nil
}

// Learn takes from the lessons the buff and summon each skill gave that the world's own recording never shows: what a
// skill gives belongs to the skill, and buffOf sets it to the character's level.
func (w *World) Learn(l *Lessons) {
	for skill, buff := range l.buffs {
		if _, ok := w.rec.buffs[skill]; !ok {
			w.rec.buffs[skill] = buff
		}
	}
	for skill, summon := range l.summons {
		if _, ok := w.rec.summons[skill]; !ok {
			w.rec.summons[skill] = summon
		}
	}
}

// Load makes the character of the recorded run at tape: the bot (through Listen) and the world take the packets the
// live server sent it up to its ready notice, and the world learns from the rest what it takes as recorded. scratch
// is a bot the world follows the whole recording on. The bot is then on the map its making left it on, whose field the
// world shows it anew.
func (w *World) Load(tape string, scratch *bot.Bot) error {
	lines, err := readTape(tape)
	if err != nil {
		return err
	}
	rec, err := study(lines, scratch)
	if err != nil {
		return fmt.Errorf("tape %s: %w", tape, err)
	}
	w.rec = rec
	w.replaying = true
	for _, line := range rec.made {
		if decoded, err := conn.Decode(line.opcode, line.body); err == nil && decoded != nil {
			w.me.Update(decoded)
		}
		if w.toBot != nil {
			w.toBot(line.opcode, line.body)
		}
	}
	w.replaying = false
	w.warp(w.me.Map, w.me.Spawn)
	w.Every(dotEvery, w.tickDots)
	w.Every(fieldTick, func() {
		if w.here != nil {
			w.here.refill()
		}
	})
	return nil
}

// Teach puts the character's skills at levels, those of the fourth advancement with every mastery book read, and its
// most HP and MP at maxHP and maxMP, both filled.
func (w *World) Teach(levels map[uint32]int, maxHP, maxMP int) {
	for _, id := range slices.Sorted(maps.Keys(levels)) {
		master := int32(0)
		if sk := w.wz.Skills[id]; sk != nil && sk.FourthClass {
			master = int32(sk.MaxLevel)
		}
		w.send(&response.UpdateSkills{SkillID: id, Level: int32(levels[id]), MasterLevel: master})
	}
	w.stats(map[constant.Stat]int32{
		constant.StatMaxHP: int32(maxHP), constant.StatMaxMP: int32(maxMP), constant.StatHP: int32(maxHP), constant.StatMP: int32(maxMP),
	}, false)
}

// Died reports whether the character died; the world has no revival.
func (w *World) Died() bool {
	return w.died
}

// Earned is what the hunt made in meso: what the character looted less what it used up.
func (w *World) Earned() int64 {
	return w.haul.Looted - w.haul.UsedUp
}

// Haul is what a hunt brought: the meso looted and used up (World.haul), how many drops fell and how many of them the
// character took, and the mobs it killed.
type Haul struct {
	Looted, UsedUp int64
	Dropped, Taken int
	Kills          map[uint32]int
}

// Haul is what the hunt brought so far.
func (w *World) Haul() Haul {
	h := w.haul
	h.Kills = maps.Clone(h.Kills)
	return h
}

// Unanswered is what the bot sent that the world has no answer for: packets by type, and skills the recorded run never
// cast.
func (w *World) Unanswered() (map[string]int, map[uint32]int) {
	return w.unanswered, w.uncast
}

// Now is the world's clock.
func (w *World) Now() time.Time {
	return w.now
}

// At runs fn when the clock reaches t; events at the same time run in the order they were set.
func (w *World) At(t time.Time, fn func()) {
	w.seq++
	heap.Push(&w.events, &event{at: t, seq: w.seq, fn: fn})
}

// Every runs fn each period from one period on.
func (w *World) Every(period time.Duration, fn func()) {
	var next func()
	next = func() {
		fn()
		w.At(w.now.Add(period), next)
	}
	w.At(w.now.Add(period), next)
}

// Run runs the events due up to until, moving the clock to each, and leaves the clock at until.
func (w *World) Run(until time.Time) {
	for len(w.events) > 0 && !w.events[0].at.After(until) {
		e := heap.Pop(&w.events).(*event)
		w.now = e.at
		e.fn()
	}
	w.now = until
}

// Listen gives the bot the packets the world sends it.
func (w *World) Listen(toBot func(opcode uint16, body []byte)) {
	w.toBot = toBot
}

// Link is the bot's connection to the world.
func (w *World) Link() bot.Link {
	return link{w}
}

type link struct{ w *World }

func (l link) Send(pkt bot.Outbound) error {
	l.w.handle(pkt)
	return nil
}

func (l link) Read() (uint16, []byte, error) {
	return 0, nil, fmt.Errorf("sim: the world sends the bot its packets itself")
}

func (link) SetDeadline(time.Time) error { return nil }
func (link) SetPongDelay(time.Duration)  {}
func (link) Close() error                { return nil }

type event struct {
	at  time.Time
	seq uint64
	fn  func()
}

type events []*event

func (h events) Len() int { return len(h) }
func (h events) Less(i, j int) bool {
	if !h[i].at.Equal(h[j].at) {
		return h[i].at.Before(h[j].at)
	}
	return h[i].seq < h[j].seq
}
func (h events) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *events) Push(x any)   { *h = append(*h, x.(*event)) }
func (h *events) Pop() any {
	old := *h
	e := old[len(old)-1]
	*h = old[:len(old)-1]
	return e
}
