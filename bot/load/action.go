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
// a travel ("go") after the errand it serves, and Town is the town its map belongs to, for the taxis there. Wait is
// how long a hold lasts.
type Action struct {
	Kind   string
	Map    uint32
	Pos    types.Point[int16]
	Portal string
	NPC    uint32
	Item   uint32
	Count  int
	Skill  uint32
	Skills []attackChoice
	Zone   []int16
	Until  map[string]float64
	Order  int
	Why    string
	Town   uint32
	Wait   time.Duration
}

func (act *Action) key() string {
	return fmt.Sprintf("%s:%d:%d:%s:%d:%d", act.Kind, act.Map, act.NPC, act.Portal, act.Item, act.Skill)
}

func (act *Action) same(o *Action) bool {
	return act.key() == o.key() && act.Pos == o.Pos
}

func (act *Action) executor(a *BotActor) executor {
	switch act.Kind {
	case "move":
		return newMoveExec(a, act.Pos)
	case "portal":
		return newPortalExec(a, act.Portal)
	case "hunt":
		return newHuntExec(a, act)
	case "use":
		return newUseExec(a, act.Item)
	case "cast":
		return newCastExec(a, act.Skill)
	case "buy", "sell":
		return newShopExec(a, act)
	case "ride", "talk":
		return newTalkExec(a, act)
	case "scroll":
		return newScrollExec(a, act.Item)
	case "revive":
		return newReviveExec(a)
	case "go":
		return newTravelExec(act)
	default:
		return &holdExec{until: a.now.Add(max(act.Wait, time.Second))}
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

// attackChoice is an attack skill the brain lets the hunt use, with what one hit of it on one mob is worth.
type attackChoice struct {
	ID    uint32
	Power float64
}
