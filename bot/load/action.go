package load

import (
	"fmt"
	"time"

	"github.com/boyism80/fm/types"
)

type statusKind uint8

const (
	running statusKind = iota
	done
	failed
)

type status struct {
	kind   statusKind
	reason string
}

func failWith(reason string) status { return status{kind: failed, reason: reason} }

// executor runs one action against the server: it sends at the client's pace and reads the answers.
type executor interface {
	tick(a *BotActor) status
	receive(a *BotActor, pkt any)
	stop(a *BotActor)
}

// Action is what the brain decided, in the brain's words; its executor is made when it starts. Order is the number
// the brain gave the action in its plan, 0 for none, by which it reads how the action ended. Why names the steps of
// a travel ("go") after the errand it serves, and Town is the town its map belongs to, for the taxis there. Till is
// when a hold ends, so a hold that a reflex cut into still ends then.
type Action struct {
	Kind   string
	Map    uint32
	Pos    types.Point[int16]
	Portal string
	NPC    uint32
	Item   uint32
	Count  int
	Skill  uint32
	// MPTime and HPTime are the seconds of hunting one MP and one HP cost the bot, the prices the brain puts on the
	// potions a ground takes. The hunt picks its attacks at its own price of MP (mpTime).
	MPTime float64
	HPTime float64
	// HPGain and MPGain are what a drink of the potions the brain priced HP and MP by gives back.
	HPGain float64
	MPGain float64
	// MesoTime is the seconds of hunting one meso is worth to the bot (memory.meso_time): what a kill's drops bring
	// is worth as much hunting as the MP spent on it costs.
	MesoTime float64
	// HPUse is the HP a second the blows of the ground take while the bot hunts there (forecast): a second an attack
	// takes costs that HP too.
	HPUse float64
	// DeathTime is the seconds from a death on the ground back to it.
	DeathTime float64
	// Boost is the attack the potion the bot keeps up on the ground adds (BotActor.boost).
	Boost int
	Until map[string]float64
	// Surplus is how many of each potion a sale sells besides the loot.
	Surplus map[uint32]int
	Order   int
	Why     string
	Town    uint32
	Till    time.Time
}

func (act *Action) key() string {
	return fmt.Sprintf("%s:%d:%d:%s:%d:%d", act.Kind, act.Map, act.NPC, act.Portal, act.Item, act.Skill)
}

func (act *Action) same(o *Action) bool {
	return act.key() == o.key() && act.Pos == o.Pos
}

// anytime reports whether the character makes the action whatever it does: the client uses an item as it falls, walks
// or strikes (SendUseItem 0x83C227), but starts nothing else before it lands.
func (act *Action) anytime() bool {
	return act.Kind == "use"
}

func (act *Action) executor(a *BotActor) executor {
	switch act.Kind {
	case "move":
		return newMoveExec(a, act.Pos, a.passing())
	case "portal":
		return newPortalExec(a, act.Portal, a.passing())
	case "hunt":
		return newHuntExec(a, act)
	case "use":
		return newUseExec(a, act.Item)
	case "cast":
		return newCastExec(a, act.Skill)
	case "buy", "sell":
		if sh, ok := a.brain.world.seller(act.NPC); ok && sh.talk {
			return newSaleExec(a, act, sh)
		}
		return newShopExec(a, act)
	case "ride", "talk":
		return newTalkExec(a, act)
	case "scroll":
		return newScrollExec(a, act.Item)
	case "warp":
		return newWarpExec(act.Map)
	case "revive":
		return newReviveExec(a)
	case "go":
		return newTravelExec(act)
	default:
		if act.Till.IsZero() {
			return &holdExec{until: a.now.Add(time.Second)}
		}
		return &holdExec{until: act.Till}
	}
}

// failure blocks an action longer each time it fails again, so the brain picks something else meanwhile.
type failure struct {
	count int
	until time.Time
	why   string
}

func (a *BotActor) fail(key, why string) {
	f := a.fails[key]
	f.count++
	f.why = why
	f.until = a.now.Add(time.Duration(min(1<<min(f.count, 6), 60)) * time.Second)
	a.fails[key] = f
}

// keepOff blocks an action until what stands in its way leaves.
func (a *BotActor) keepOff(key, why string, until time.Time) {
	f := a.fails[key]
	f.count++
	f.why = why
	f.until = until
	a.fails[key] = f
}

func (a *BotActor) blocked(key string) bool {
	f, ok := a.fails[key]
	return ok && a.now.Before(f.until)
}

type holdExec struct{ until time.Time }

func (e *holdExec) tick(a *BotActor) status {
	if a.now.Before(e.until) {
		return status{kind: running}
	}
	return status{kind: done}
}

func (e *holdExec) receive(*BotActor, any) {}
func (e *holdExec) stop(*BotActor)         {}
