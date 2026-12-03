package load

import (
	"fmt"
	"strings"
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
)

// A talk that has not moved the bot or given it the item this long after the click did not work.
const talkTimeout = 10 * time.Second

// The bot waits this long after the item comes, or after the NPC's last words, for what the talk does next: a warp
// or the item right after the words still counts.
const talkTail = time.Second

// talkExec talks to an NPC as a player does to a taxi driver, a ticket seller, or a boarding clerk: walks to it,
// clicks, goes on through its words, picks the destination it offers (the town map, or on a menu the option the brain
// counted), says yes, and is done when the bot lands in another map or gets the item it went for. A talk whose
// last words came without either was declined, as a clerk declines before the ship is ready.
type talkExec struct {
	act      *Action
	approach npcApproach
	from     uint32
	had      int
	got      time.Time
	clicked  time.Time
	closed   time.Time
	refused  string
}

func newTalkExec(a *BotActor, act *Action) *talkExec {
	return &talkExec{act: act, from: a.b.Map, had: a.itemCount(act.Item)}
}

func (e *talkExec) tick(a *BotActor) status {
	if a.b.Map != e.from {
		return status{kind: done}
	}
	if e.got.IsZero() && e.act.Item != 0 && a.itemCount(e.act.Item) > e.had {
		e.got = a.now
	}
	if !e.got.IsZero() && (!e.closed.IsZero() || a.now.Sub(e.got) > talkTail) {
		return status{kind: done}
	}
	if e.refused != "" {
		return failWith(e.refused)
	}
	if !e.closed.IsZero() && a.now.Sub(e.closed) > talkTail {
		return failWith("DECLINED")
	}
	if !e.clicked.IsZero() {
		if a.now.Sub(e.clicked) > talkTimeout {
			return failWith("NO_ANSWER")
		}
		return status{kind: running}
	}

	oid, st, near := e.approach.tick(a, e.act.NPC)
	if !near {
		return st
	}
	if err := a.b.Send(&request.NpcClick{OID: oid}); err != nil {
		return failWith("SEND")
	}
	e.clicked = a.now
	return status{kind: running}
}

// receive answers the NPC and closes its last words, or any words once the item came. A list without the
// destination is closed, and the brain hears NO_ROUTE.
func (e *talkExec) receive(a *BotActor, pkt any) {
	if e.clicked.IsZero() || e.refused != "" {
		return
	}
	switch p := pkt.(type) {
	case *response.Dialog:
		if !p.Next || a.itemCount(e.act.Item) > e.had {
			_ = a.b.Send(&request.Dialog{DialogType: p.Type})
			e.closed = a.now
			return
		}
		_ = a.b.Send(&request.Dialog{DialogType: p.Type, Next: true})
	case *response.DialogYesNo:
		_ = a.b.Send(&request.Dialog{DialogType: constant.DialogTypeYesNo, Next: true})
	case *response.DialogList:
		if pick, ok := e.option(p.Selections); ok {
			_ = a.b.Send(&request.Dialog{DialogType: constant.DialogTypeList, Next: true, Selected: uint32(pick)})
			return
		}
		_ = a.b.Send(&request.Dialog{DialogType: constant.DialogTypeList})
		e.refused = "NO_ROUTE"
	}
}

// option is the list entry naming the destination map; a list naming none is a menu, and the bot takes the entry the
// brain counted (from 1).
func (e *talkExec) option(options []string) (int, bool) {
	dest := fmt.Sprintf("#m%d#", e.act.Map)
	for i, text := range options {
		if strings.Contains(text, dest) {
			return i, true
		}
	}
	if e.act.Count > 0 {
		return e.act.Count - 1, e.act.Count <= len(options)
	}
	return 0, false
}

func (e *talkExec) stop(a *BotActor) {
	e.approach.stop(a)
}

func (a *BotActor) itemCount(id uint32) int {
	if id == 0 {
		return 0
	}
	total := 0
	for _, items := range a.b.Items {
		for _, item := range items {
			if item.ItemID == id {
				total += int(item.Count)
			}
		}
	}
	return total
}
