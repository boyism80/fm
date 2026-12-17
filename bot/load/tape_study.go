package load

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/bot/conn"
	"github.com/boyism80/fm/common/config"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/dto"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/stream"
	"github.com/boyism80/fm/types"
)

// studyKinds are what a character's time on a tape goes to, in the order a study writes them: attacking, walking
// (ropes and ladders too), in the air, standing, casting a buff, and away on a map it earned nothing on (a town, a
// way between grounds).
var studyKinds = []string{"attack", "walk", "air", "stand", "buff", "away"}

// studySlot is the grain at which a study books the time.
const studySlot = 50 * time.Millisecond

// studyKillCredit is how long after the character last struck a mob a death of the mob is its kill.
const studyKillCredit = 10 * time.Second

// studySpot is the grid a study counts the places the character attacked from in.
const studySpot = 100

// The move commands of the client's path (MovePath_Record) a study tells apart: the teleport skill (UserLocal_ApplyTeleport
// records 4), the flash jump (UserLocal_TryFlashJump records 6), and the jump down a floor (15).
const (
	moveTeleport  = 4
	moveFlashJump = 6
	moveJumpDown  = 15
)

var moveNames = map[uint8]string{moveTeleport: "TELEPORT", moveFlashJump: "FLASHJUMP", moveJumpDown: "JUMPDOWN"}

// studyQuiet are the requests a client sends on its own all the time (pings, regen, the mobs it controls), left out of
// the timeline.
var studyQuiet = map[uint16]bool{
	uint16((&request.Pong{}).Opcode()):         true,
	uint16((&request.HealOverTime{}).Opcode()): true,
}

// studyRequests name the other requests the timeline shows by their type.
var studyRequests = func() map[uint16]string {
	names := make(map[uint16]string)
	for _, r := range []interface{ Opcode() byte }{
		&request.ItemLoot{}, &request.UseReturnScroll{}, &request.Warp{}, &request.UseInnerPortal{}, &request.SkillEffect{},
		&request.CancelBuff{}, &request.NpcClick{}, &request.NpcShop{}, &request.SummonAttack{}, &request.DistributeAP{},
		&request.DistributeSP{}, &request.MoveItem{}, &request.UseChair{}, &request.CancelChair{}, &request.PetLoot{},
	} {
		names[uint16(r.Opcode())] = reflect.TypeOf(r).Elem().Name()
	}
	return names
}()

// tapeStudy is what a tape shows a character did, from the ready notice of the setup (playerModeDone), which a load bot
// gets at the end of its setup and a player's hunt at its start (/사냥시작), to the tape's end. A bot's tape and a
// player's are read by the same rules, so the two set side by side.
type tapeStudy struct {
	wz *wz.Resources
	me *bot.Bot
	// opening is what the character held when the hunt began.
	opening wealth
	// deaths is how many times the character's HP fell to 0.
	deaths int
	// gained and paid are the meso the hunt took in (drops, sales) and paid out (shops, fares).
	gained, paid int64
	// fell is the meso that fell new on the maps the character was in, its kills' and anyone's there.
	fell int64
	// ahead is whether the character sends its moves before it plays them, as a load bot does (moveLead), rather than
	// after, as a game client does; played is when the last move it sent ends.
	ahead   bool
	played  time.Time
	ready   bool
	start   time.Time
	end     time.Time
	maps    map[uint32]*studyMap
	minutes []*studyMinute

	// spans are the intervals of each kind the tape shows, booked into the minutes at the end; moves are those of the
	// moves alone, in the order played, which tell whether an attack was made in the air.
	spans []studySpan
	moves []studySpan
	// track is where the moves put the character and when, in the order played.
	track []studyPoint
	// attacks are the attacks sent, placed and judged on the ground or in the air once every move is read: the client
	// sends an attack as it starts and the moves around it later.
	attacks []*studyAttack
	events  []studyEvent
	// struck is when the character last struck each mob.
	struck map[uint32]time.Time
	// airborne and climbing are whether the last move played left the character in the air and on a rope or ladder.
	airborne bool
	climbing bool
	// floor is the floor the character last stood on, nil after a warp.
	floor *lane

	// visit counts the maps the character entered; mobs are the mobs struck on this one that still live, engaged every
	// mob struck, and mobTracks where the moves of each mob put it and when (mobPlayed: when its last path sent ends).
	visit     int
	mobs      map[uint32]*studyMob
	engaged   []*studyMob
	mobTracks map[studyMobKey][]studyPoint
	mobPlayed map[studyMobKey]time.Time
}

type studySpan struct {
	from, to time.Time
	kind     string
	mapID    uint32
}

type studyPoint struct {
	at    time.Time
	mapID uint32
	pos   types.Point[int16]
}

type studyAttack struct {
	at    time.Time
	mapID uint32
	kind  string
	info  dto.AttackInfo
	delay time.Duration
	air   bool
	// targets are the mobs it hit; switched is whether it hit none of the mobs the attack before hit while one of them
	// still lived.
	targets  []studyTarget
	switched bool
}

// studyEvent is one line of the timeline: what the character did or met at a time, on a map; an attack's line is
// written once the attack is placed.
type studyEvent struct {
	at     time.Time
	mapID  uint32
	text   string
	attack *studyAttack
}

type studyMap struct {
	exp, kills int64
	attacks    int
	airAttacks int
	targets    int
	skills     map[uint32]int
	casts      map[uint32]int
	spots      map[types.Point[int16]]int
	struck     int
	damage     int64
	potions    int
	loots      int
	leaps      int
	teleports  int
	flashJumps int
	jumpDowns  int
	climbs     int
	switches   int
	goneHits   int
	mobs       int64
	mobSamples int64
}

type studyMinute struct {
	spent      map[string]time.Duration
	exp, kills int64
	attacks    int
	airAttacks int
	teleports  int
	flashJumps int
	struck     int
	potions    int
	loots      int
	mapID      uint32
	mobs       int64
	samples    int64
}

// StudyTapes reads the tapes of players and of load bots and writes what each shows, side by side, and the timeline of
// each next to its tape (<tape>.timeline.txt).
func StudyTapes(cfg *config.Bot, resources *wz.Resources, players, bots []string, out io.Writer) error {
	for _, path := range append(slices.Clone(players), bots...) {
		s, err := studyTape(cfg, resources, path, slices.Contains(bots, path))
		if err != nil {
			return err
		}
		s.write(out, path)
		f, err := os.Create(path + ".timeline.txt")
		if err != nil {
			return err
		}
		w := bufio.NewWriter(f)
		s.writeTimeline(w)
		if err := w.Flush(); err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		fmt.Fprintf(out, "timeline %s.timeline.txt\n", path)
	}
	return nil
}

func studyTape(cfg *config.Bot, resources *wz.Resources, path string, ahead bool) (*tapeStudy, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	me, err := bot.New(cfg, "study", 1)
	if err != nil {
		return nil, err
	}
	s := &tapeStudy{wz: resources, me: me, ahead: ahead, maps: make(map[uint32]*studyMap), struck: make(map[uint32]time.Time),
		mobs: make(map[uint32]*studyMob), mobTracks: make(map[studyMobKey][]studyPoint), mobPlayed: make(map[studyMobKey]time.Time)}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1<<20), 1<<24)
	for scanner.Scan() {
		parts := strings.Split(scanner.Text(), " ")
		if len(parts) < 3 {
			continue
		}
		ms, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("tape %s: %w", path, err)
		}
		opcode, err := strconv.ParseUint(parts[2], 16, 16)
		if err != nil {
			return nil, fmt.Errorf("tape %s: %w", path, err)
		}
		var body []byte
		if len(parts) > 3 {
			if body, err = hex.DecodeString(parts[3]); err != nil {
				return nil, fmt.Errorf("tape %s: %w", path, err)
			}
		}
		at := time.UnixMilli(ms)
		if parts[1] == "in" {
			s.receive(at, uint16(opcode), body)
		} else {
			s.send(at, uint16(opcode), body)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if !s.ready {
		return nil, fmt.Errorf("tape %s never reaches the ready notice %q", path, playerModeDone)
	}
	s.place()
	s.placeTargets()
	s.book()
	return s, nil
}

func (s *tapeStudy) ground(id uint32) *studyMap {
	m := s.maps[id]
	if m == nil {
		m = &studyMap{skills: make(map[uint32]int), casts: make(map[uint32]int), spots: make(map[types.Point[int16]]int)}
		s.maps[id] = m
	}
	return m
}

func (s *tapeStudy) minute(at time.Time) *studyMinute {
	i := max(0, int(at.Sub(s.start)/time.Minute))
	for len(s.minutes) <= i {
		s.minutes = append(s.minutes, &studyMinute{spent: make(map[string]time.Duration)})
	}
	return s.minutes[i]
}

func (s *tapeStudy) event(at time.Time, format string, args ...any) {
	s.events = append(s.events, studyEvent{at: at, mapID: s.me.Map, text: fmt.Sprintf(format, args...)})
}

func (s *tapeStudy) receive(at time.Time, opcode uint16, body []byte) {
	pkt, err := conn.Decode(opcode, body)
	if err != nil || pkt == nil {
		return
	}
	level, exp, hp, meso, mapID := s.me.Level, s.me.EXP, s.me.HP, s.me.Meso, s.me.Map
	s.me.Update(pkt)
	if s.ready && s.me.Meso > meso {
		s.gained += int64(s.me.Meso - meso)
	} else if s.ready {
		s.paid += int64(meso - s.me.Meso)
	}
	switch p := pkt.(type) {
	case *response.Warp:
		s.leaveMobs()
	case *response.SpawnMob:
		s.mobSeen(at, p.Mob.OID, p.Mob.Position)
	case *response.StartControlMob:
		if p.Mob != nil {
			s.mobSeen(at, p.Mob.OID, p.Mob.Position)
		}
	case *response.MoveMob:
		s.mobMoved(at, p.OID, false, p.Movements)
	}
	if n, ok := pkt.(*response.Notice); ok && !s.ready && strings.Contains(n.Message, playerModeDone) {
		s.ready, s.start = true, at
		s.opening = newWealth(s.me, s.wz)
	}
	if !s.ready {
		return
	}
	s.end = at
	s.minute(at).mapID = s.me.Map
	// A drop already lying on a map the character comes into fell before it saw it, or is someone else's.
	if p, ok := pkt.(*response.SpawnMeso); ok && p.Animation != constant.DropItemAnimationTypeNone {
		s.fell += int64(p.Count)
	}
	switch p := pkt.(type) {
	case *response.Warp:
		s.event(at, "warp %d -> %d", mapID, s.me.Map)
	case *response.UpdateStats:
		if hp > 0 && s.me.HP == 0 {
			s.deaths++
			s.event(at, "died")
		}
		if _, ok := p.Stats[constant.StatEXP]; !ok {
			return
		}
		gained := int64(s.me.EXP) - int64(exp)
		for lv := level; lv < s.me.Level; lv++ {
			if int(lv) < len(s.wz.ExpTable) {
				gained += int64(s.wz.ExpTable[lv])
			}
		}
		if gained > 0 {
			s.ground(s.me.Map).exp += gained
			s.minute(at).exp += gained
			s.event(at, "exp +%d", gained)
		}
		if s.me.Level > level {
			s.event(at, "level up %d", s.me.Level)
		}
	case *response.DieMob:
		last, ok := s.struck[p.OID]
		killed := ok && at.Sub(last) < studyKillCredit
		if killed {
			s.ground(s.me.Map).kills++
			s.minute(at).kills++
			s.event(at, "kill mob %d", p.OID)
		}
		s.mobDied(at, p.OID, killed, int(p.AnimationType))
		delete(s.struck, p.OID)
	case *response.ShowMobHp:
		if m := s.mobs[p.OID]; m != nil {
			m.hpBar = int(p.Percentage)
			s.event(at, "mob %d#%d hp bar %d%%", m.mobID, p.OID, p.Percentage)
		}
	case *response.InventoryOperation:
		if p.FromDrop {
			s.ground(s.me.Map).loots++
			s.minute(at).loots++
			s.event(at, "loot")
		}
	}
}

func (s *tapeStudy) send(at time.Time, opcode uint16, body []byte) {
	if !s.ready {
		return
	}
	s.end = at
	reader := stream.NewStreamReader(&body, stream.LittleEndian)
	g := s.ground(s.me.Map)
	m := s.minute(at)
	m.mapID = s.me.Map
	m.mobs += int64(len(s.me.Mobs))
	m.samples++
	g.mobs += int64(len(s.me.Mobs))
	g.mobSamples++
	switch opcode {
	case uint16((&request.MovePlayer{}).Opcode()):
		var p request.MovePlayer
		p.Deserialize(reader)
		s.moved(at, p.Position, p.Fragments)
	case uint16((&request.Attack{}).Opcode()):
		var p request.Attack
		p.Deserialize(reader)
		s.attacked(at, "melee", p.ToAttackInfo())
	case uint16((&request.RangedAttack{}).Opcode()):
		var p request.RangedAttack
		p.Deserialize(reader)
		s.attacked(at, "ranged", p.ToAttackInfo())
	case uint16((&request.MagicAttack{}).Opcode()):
		var p request.MagicAttack
		p.Deserialize(reader)
		s.attacked(at, "magic", p.ToAttackInfo())
	case uint16((&request.Damaged{}).Opcode()):
		var p request.Damaged
		p.Deserialize(reader)
		g.struck++
		g.damage += int64(p.Damage)
		m.struck++
		s.event(at, "struck %d by mob %d (%d) type %d", p.Damage, p.MobID, p.OID, p.Type)
	case uint16((&request.UseItem{}).Opcode()):
		var p request.UseItem
		p.Deserialize(reader)
		g.potions++
		m.potions++
		s.event(at, "use item %d", p.ItemID)
	case uint16((&request.ActiveSkill{}).Opcode()):
		var p request.ActiveSkill
		p.Deserialize(reader)
		g.casts[p.SkillID]++
		// A skill that lasts (a buff, a summon) takes the time of its action; one that does not (a teleport, a flash
		// jump) is a move, and its moves take the time.
		if sk := s.wz.Skills[p.SkillID]; sk != nil {
			if d := sk.GetLevelData(int(p.SkillLevel)); d != nil && d.Time > 0 {
				s.spans = append(s.spans, studySpan{from: at, to: at.Add(s.castDelay(p.SkillID)), kind: "buff", mapID: s.me.Map})
				s.event(at, "buff %d lv %d for %s", p.SkillID, p.SkillLevel, d.Time)
				return
			}
		}
		s.event(at, "skill %d lv %d", p.SkillID, p.SkillLevel)
	case uint16((&request.MoveMob{}).Opcode()):
		var p request.MoveMob
		p.Deserialize(reader)
		s.mobMoved(at, p.OID, true, p.Movements)
	case uint16((&request.NormalChat{}).Opcode()):
		var p request.NormalChat
		p.Deserialize(reader)
		s.event(at, "chat %q", p.Message)
	default:
		if studyQuiet[opcode] {
			return
		}
		if name, ok := studyRequests[opcode]; ok {
			s.event(at, "%s", name)
			return
		}
		s.event(at, "request 0x%02X", opcode)
	}
}

// moved books the fragments of a move over the time they were played, puts each on the track and the timeline. A game
// client sends what it played since its last move, so they end at the packet. A load bot sends a plain move so too
// (Bot.Play), but on the tick after it ends: one that starts less than a tick after the one before goes on from where
// that one ended. It plays its other moves in turn: the first of a walk from when it sends it, and the rest, which it
// sends up to moveLead early, as the one before ends.
func (s *tapeStudy) moved(at time.Time, start types.Vector2[int16], fragments []dto.MoveFragment) {
	var total time.Duration
	for _, f := range fragments {
		total += fragmentDuration(f)
	}
	from := at.Add(-total)
	switch {
	case s.ahead && !bot.Playable(fragments):
		from = at
		if s.played.After(at) {
			from = s.played
		}
	case s.ahead && s.played.Before(from) && from.Sub(s.played) < tickInterval:
		from = s.played
	}
	s.track = append(s.track, studyPoint{at: from, mapID: s.me.Map, pos: types.Point[int16]{X: start.X, Y: start.Y}})
	g := s.ground(s.me.Map)
	m := s.minute(at)
	steps := make([]string, 0, len(fragments))
	for _, f := range fragments {
		d := fragmentDuration(f)
		kind, air, climb := s.fragmentKind(f)
		switch f.GetCommand() {
		case moveTeleport:
			g.teleports++
			m.teleports++
		case moveFlashJump:
			g.flashJumps++
			m.flashJumps++
		case moveJumpDown:
			g.jumpDowns++
		default:
			if air && !s.airborne {
				g.leaps++
			}
		}
		if climb && !s.climbing {
			g.climbs++
		}
		s.airborne, s.climbing = air, climb
		if d > 0 {
			sp := studySpan{from: from, to: from.Add(d), kind: kind, mapID: s.me.Map}
			s.spans = append(s.spans, sp)
			s.moves = append(s.moves, sp)
		}
		from = from.Add(d)
		step := fmt.Sprintf("%s/%d %dms", stanceName(f.GetStance()), f.GetCommand(), d.Milliseconds())
		if name, ok := moveNames[f.GetCommand()]; ok {
			step = fmt.Sprintf("%s %dms", name, d.Milliseconds())
		}
		var landed *lane
		if p, ok := fragmentPosition(f); ok {
			s.track = append(s.track, studyPoint{at: from, mapID: s.me.Map, pos: p})
			step += fmt.Sprintf(" (%d,%d)", p.X, p.Y)
			if !air && !climb {
				landed = s.stand(p)
			}
		}
		steps = append(steps, step)
		if landed != nil {
			s.event(at, "move %s", strings.Join(steps, ", "))
			steps = steps[:0]
			s.event(at, "floor %s", s.floorMobs(from, landed))
		}
	}
	s.played = from
	if len(steps) > 0 {
		s.event(at, "move %s", strings.Join(steps, ", "))
	}
}

// fragmentKind is what a fragment of a move spends its time on, whether it leaves the character in the air (off every
// foothold, not on a rope or ladder), and whether on a rope or ladder.
func (s *tapeStudy) fragmentKind(f dto.MoveFragment) (kind string, air, climb bool) {
	stance := constant.StanceKind(f.GetStance() &^ 1)
	if stance == constant.StanceLadder || stance == constant.StanceRope {
		return "walk", false, true
	}
	switch m := f.(type) {
	case *dto.AbsoluteLifeMovement:
		switch {
		case m.Foothold == 0:
			return "air", true, false
		case stance == constant.StanceWalk || m.Velocity.X != 0:
			return "walk", false, false
		}
		return "stand", false, false
	case *dto.RelativeLifeMovement, *dto.JumpDownMovement:
		return "air", true, false
	case *dto.TeleportMovement:
		return "walk", m.Foothold == 0, false
	}
	switch stance {
	case constant.StanceJump:
		return "air", true, false
	case constant.StanceWalk:
		return "walk", s.airborne, false
	}
	return "stand", s.airborne, false
}

func (s *tapeStudy) attacked(at time.Time, kind string, info dto.AttackInfo) {
	g := s.ground(s.me.Map)
	m := s.minute(at)
	g.attacks++
	m.attacks++
	g.targets += len(info.Damages)
	g.skills[info.Skill]++
	var targets []studyTarget
	for _, pair := range info.Damages {
		t := s.strike(at, pair)
		if !t.gone {
			s.struck[pair.OID] = at
		}
		targets = append(targets, t)
	}
	delay := 600
	if action := info.Unk &^ 0x80; int(action) < len(actionNames) {
		if d := s.wz.Actions[actionNames[action]].Delay; d > 0 {
			delay = d
		}
	}
	a := &studyAttack{at: at, mapID: s.me.Map, kind: kind, info: info, delay: time.Duration(delay*(int(info.Display)+10)/16) * time.Millisecond, targets: targets}
	s.attacks = append(s.attacks, a)
	s.events = append(s.events, studyEvent{at: at, mapID: s.me.Map, attack: a})
	s.spans = append(s.spans, studySpan{from: at, to: at.Add(a.delay), kind: "attack", mapID: s.me.Map})
}

// place puts each attack where the moves had the character when it was sent, and in the air when a move in the air
// covers it.
func (s *tapeStudy) place() {
	for _, a := range s.attacks {
		g := s.ground(a.mapID)
		if p, ok := s.position(a.at, a.mapID); ok {
			g.spots[types.Point[int16]{X: p.X / studySpot * studySpot, Y: p.Y / studySpot * studySpot}]++
		}
		i := sort.Search(len(s.moves), func(i int) bool { return s.moves[i].to.After(a.at) })
		if i < len(s.moves) && !s.moves[i].from.After(a.at) && s.moves[i].mapID == a.mapID && s.moves[i].kind == "air" {
			a.air = true
			g.airAttacks++
			s.minute(a.at).airAttacks++
		}
	}
}

// position is where the track last put the character at or before a time on a map.
func (s *tapeStudy) position(at time.Time, mapID uint32) (types.Point[int16], bool) {
	i := sort.Search(len(s.track), func(i int) bool { return s.track[i].at.After(at) })
	if i == 0 || s.track[i-1].mapID != mapID {
		return types.Point[int16]{}, false
	}
	return s.track[i-1].pos, true
}

func (s *tapeStudy) castDelay(skill uint32) time.Duration {
	if sk := s.wz.Skills[skill]; sk != nil && len(sk.Actions) > 0 {
		if d := s.wz.Actions[sk.Actions[0]].Delay; d > 0 {
			return time.Duration(d) * time.Millisecond
		}
	}
	return 600 * time.Millisecond
}

// book lays the spans over the tape's time slot by slot, an attack over a cast over a move, standing where nothing was
// sent, and the time on a map the character earned nothing on away.
func (s *tapeStudy) book() {
	rank := map[string]int{"attack": 4, "buff": 3, "walk": 2, "air": 2, "stand": 1}
	slots := int(s.end.Sub(s.start)/studySlot) + 1
	kinds := make([]string, slots)
	maps := make([]uint32, slots)
	for _, sp := range s.spans {
		for i := max(0, int(sp.from.Sub(s.start)/studySlot)); i < slots && s.start.Add(time.Duration(i)*studySlot).Before(sp.to); i++ {
			if rank[sp.kind] >= rank[kinds[i]] {
				kinds[i], maps[i] = sp.kind, sp.mapID
			}
		}
	}
	var last uint32
	for i := range kinds {
		if maps[i] != 0 {
			last = maps[i]
		}
		kind := kinds[i]
		if kind == "" {
			kind = "stand"
		}
		if g := s.maps[last]; g != nil && g.exp == 0 {
			kind = "away"
		}
		at := s.start.Add(time.Duration(i) * studySlot)
		s.minute(at).spent[kind] += studySlot
	}
}

func (s *tapeStudy) write(out io.Writer, path string) {
	fmt.Fprintf(out, "== %s\n", path)
	fmt.Fprintf(out, "character class=%d level=%d str=%d dex=%d int=%d luk=%d hp=%d mp=%d, %s\n",
		s.me.Class, s.me.Level, s.me.Str, s.me.Dex, s.me.Int, s.me.Luk, s.me.MaxHP, s.me.MaxMP, s.end.Sub(s.start).Round(time.Second))
	fmt.Fprintf(out, "minute %s exp kills attacks air teleports flashjumps struck potions loots mobs map\n", strings.Join(studyKinds, " "))
	total := &studyMinute{spent: make(map[string]time.Duration)}
	for i, m := range s.minutes {
		parts := make([]string, 0, len(studyKinds))
		for _, k := range studyKinds {
			parts = append(parts, fmt.Sprintf("%.1f", m.spent[k].Seconds()))
			total.spent[k] += m.spent[k]
		}
		mobs := 0.0
		if m.samples > 0 {
			mobs = float64(m.mobs) / float64(m.samples)
		}
		fmt.Fprintf(out, "%d %s %d %d %d %d %d %d %d %d %d %.1f %d\n", i+1, strings.Join(parts, " "), m.exp, m.kills, m.attacks, m.airAttacks,
			m.teleports, m.flashJumps, m.struck, m.potions, m.loots, mobs, m.mapID)
		total.exp += m.exp
		total.kills += m.kills
	}
	minutes := s.end.Sub(s.start).Minutes()
	if minutes > 0 {
		parts := make([]string, 0, len(studyKinds))
		for _, k := range studyKinds {
			parts = append(parts, fmt.Sprintf("%s=%.0f%%", k, 100*total.spent[k].Minutes()/minutes))
		}
		fmt.Fprintf(out, "total exp/min=%.0f kills/min=%.1f deaths=%d %s\n", float64(total.exp)/minutes, float64(total.kills)/minutes, s.deaths, strings.Join(parts, " "))
		closing := newWealth(s.me, s.wz)
		net := closing.total() - s.opening.total()
		fmt.Fprintf(out, "meso start=%d end=%d change=%+d supplies=%+d goods=%+d net=%+d net/min=%.0f gained=%d paid=%d fell=%d\n", s.opening.meso, closing.meso,
			closing.meso-s.opening.meso, closing.supplies-s.opening.supplies, closing.goods-s.opening.goods, net, float64(net)/minutes, s.gained, s.paid, s.fell)
	}
	ids := make([]uint32, 0, len(s.maps))
	for id := range s.maps {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return s.maps[ids[i]].exp > s.maps[ids[j]].exp })
	for _, id := range ids {
		g := s.maps[id]
		targets, mobs := 0.0, 0.0
		if g.attacks > 0 {
			targets = float64(g.targets) / float64(g.attacks)
		}
		if g.mobSamples > 0 {
			mobs = float64(g.mobs) / float64(g.mobSamples)
		}
		fmt.Fprintf(out, "map %d exp=%d kills=%d attacks=%d air=%d targets/attack=%.2f struck=%d damage=%d potions=%d loots=%d mobs=%.1f\n",
			id, g.exp, g.kills, g.attacks, g.airAttacks, targets, g.struck, g.damage, g.potions, g.loots, mobs)
		fmt.Fprintf(out, "  moves leaps=%d teleports=%d flashjumps=%d jumpdowns=%d climbs=%d\n", g.leaps, g.teleports, g.flashJumps, g.jumpDowns, g.climbs)
		fmt.Fprintf(out, "  attack skills %s\n", topCounts(g.skills, 8, func(k uint32) string { return strconv.FormatUint(uint64(k), 10) }))
		fmt.Fprintf(out, "  other skills %s\n", topCounts(g.casts, 8, func(k uint32) string { return strconv.FormatUint(uint64(k), 10) }))
		s.writeMobs(out, id)
		fmt.Fprintf(out, "  spots %s\n", topCounts(g.spots, 8, func(p types.Point[int16]) string { return fmt.Sprintf("(%d,%d)", p.X, p.Y) }))
	}
}

// writeTimeline writes every event of the tape from its ready notice, one a line: seconds since then, the map, where
// the moves had the character, and what happened.
func (s *tapeStudy) writeTimeline(w io.Writer) {
	sort.SliceStable(s.events, func(i, j int) bool { return s.events[i].at.Before(s.events[j].at) })
	for _, e := range s.events {
		text := e.text
		if a := e.attack; a != nil {
			place := "ground"
			if a.air {
				place = "air"
			}
			var damage int64
			for _, pair := range a.info.Damages {
				for _, d := range pair.DamagePairs {
					damage += int64(d.Damage)
				}
			}
			me, placed := s.position(a.at, a.mapID)
			text = fmt.Sprintf("attack %s skill %d %s targets %d hits %d damage %d action %d speed %d | %s",
				a.kind, a.info.Skill, place, len(a.info.Damages), a.info.Hits, damage, a.info.Unk&^0x80, a.info.WeaponAttack, s.targetsText(a, me, placed))
		}
		pos := "(?)"
		if p, ok := s.position(e.at, e.mapID); ok {
			pos = fmt.Sprintf("(%d,%d)", p.X, p.Y)
		}
		fmt.Fprintf(w, "%9.3f %d %s %s\n", e.at.Sub(s.start).Seconds(), e.mapID, pos, text)
	}
}

func topCounts[K comparable](counts map[K]int, n int, name func(K) string) string {
	keys := make([]K, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return counts[keys[i]] > counts[keys[j]] })
	parts := make([]string, 0, n)
	for i, k := range keys {
		if i == n {
			break
		}
		parts = append(parts, fmt.Sprintf("%s:%d", name(k), counts[k]))
	}
	return strings.Join(parts, " ")
}

func stanceName(stance uint8) string {
	switch constant.StanceKind(stance &^ 1) {
	case constant.StanceWalk:
		return "walk"
	case constant.StanceStanding:
		return "stand"
	case constant.StanceJump:
		return "jump"
	case constant.StanceAttack:
		return "attack"
	case constant.StanceProne:
		return "prone"
	case constant.StanceLadder:
		return "ladder"
	case constant.StanceRope:
		return "rope"
	case constant.StanceSit:
		return "sit"
	}
	return fmt.Sprintf("stance%d", stance)
}

func fragmentDuration(f dto.MoveFragment) time.Duration {
	switch m := f.(type) {
	case *dto.AbsoluteLifeMovement:
		return time.Duration(m.Duration) * time.Millisecond
	case *dto.StanceMovement:
		return time.Duration(m.Duration) * time.Millisecond
	case *dto.ChairMovement:
		return time.Duration(m.Duration) * time.Millisecond
	case *dto.JumpDownMovement:
		return time.Duration(m.Duration) * time.Millisecond
	case *dto.RelativeLifeMovement:
		return time.Duration(m.Duration) * time.Millisecond
	case *dto.TeleportMovement:
		return time.Duration(m.Duration) * time.Millisecond
	}
	return 0
}

func fragmentPosition(f dto.MoveFragment) (types.Point[int16], bool) {
	switch m := f.(type) {
	case *dto.AbsoluteLifeMovement:
		return types.Point[int16]{X: m.Position.X, Y: m.Position.Y}, true
	case *dto.ChairMovement:
		return types.Point[int16]{X: m.Position.X, Y: m.Position.Y}, true
	case *dto.JumpDownMovement:
		return types.Point[int16]{X: m.Position.X, Y: m.Position.Y}, true
	case *dto.TeleportMovement:
		return types.Point[int16]{X: m.Position.X, Y: m.Position.Y}, true
	}
	return types.Point[int16]{}, false
}
