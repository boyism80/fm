package game

import (
	"log"
	"math/rand"

	"github.com/boyism80/fm/maple/constant"
	pconst "github.com/boyism80/fm/protocol/constant"
	lua "github.com/yuin/gopher-lua"
)

const (
	rockPaperScissorsMaxWins = 10
	rockPaperScissorsLost    = -1
)

type rockPaperScissorsState uint8

const (
	rockPaperScissorsReady rockPaperScissorsState = iota
	rockPaperScissorsChoosing
	rockPaperScissorsWon
	rockPaperScissorsOver
)

// RockPaperScissorsTerms is what one run costs and wins: Certificates[n] is for n+1 wins in a row.
// A new run needs the host on the map; without a host the game goes on for as long as the player likes.
type RockPaperScissorsTerms struct {
	Host         *Npc
	Fee          int32
	Certificates []uint32
}

type RockPaperScissors struct {
	owner *Character
	terms RockPaperScissorsTerms
	state rockPaperScissorsState
	wins  int8
}

func (d *Dialog) OpenRockPaperScissors(thread *lua.LState, npcID uint32, terms RockPaperScissorsTerms) error {
	if !d.canOpenWindow(thread) {
		return ErrDialogBusy
	}
	d.rockPaperScissors = &RockPaperScissors{owner: d.owner, terms: terms}
	d.owner.listener.OnRockPaperScissorsOpened(d.owner, npcID)
	return nil
}

func (d *Dialog) CloseRockPaperScissors() {
	if d.rockPaperScissors == nil {
		return
	}
	d.leaveRockPaperScissors()
	d.owner.listener.OnRockPaperScissorsMode(d.owner, pconst.RockPaperScissorsClosed)
}

func (d *Dialog) leaveRockPaperScissors() {
	if d.rockPaperScissors == nil {
		return
	}
	d.rockPaperScissors.takeCertificate()
	d.rockPaperScissors = nil
}

func (r *RockPaperScissors) Start() {
	if r.state != rockPaperScissorsReady || r.endWithoutHost() {
		return
	}
	entry := ExchangeSpec{Cost: ExchangeSide{Meso: r.terms.Fee}}
	won := entry
	if len(r.terms.Certificates) > 0 {
		won.Reward.Items = map[uint32]uint16{r.terms.Certificates[0]: 1}
	}
	switch won.Valid(r.owner, r.owner.escrow) {
	case ExchangeOK:
	case ExchangeLackCost:
		r.Refuse(true)
		return
	default:
		r.Refuse(false)
		return
	}
	r.owner.Exchange(entry)
	r.state = rockPaperScissorsChoosing
	r.owner.listener.OnRockPaperScissorsMode(r.owner, pconst.RockPaperScissorsStarted)
}

// Choose leaves a draw in the same state: the client lets the player choose again by itself.
func (r *RockPaperScissors) Choose(hand pconst.RockPaperScissorsHand) {
	if r.state != rockPaperScissorsChoosing || hand >= pconst.RockPaperScissorsHandCount {
		return
	}
	opponent := pconst.RockPaperScissorsHand(rand.Intn(int(pconst.RockPaperScissorsHandCount)))
	switch opponent {
	case hand:
	case (hand + 1) % pconst.RockPaperScissorsHandCount:
		r.lose()
	default:
		r.wins++
		r.stakeCertificate()
		r.state = rockPaperScissorsWon
		if r.wins == rockPaperScissorsMaxWins {
			r.state = rockPaperScissorsOver
		}
	}
	r.owner.listener.OnRockPaperScissorsResult(r.owner, opponent, r.wins)
}

func (r *RockPaperScissors) TimeOut() {
	if r.state != rockPaperScissorsChoosing {
		return
	}
	r.lose()
	r.owner.listener.OnRockPaperScissorsMode(r.owner, pconst.RockPaperScissorsTimedOut)
}

func (r *RockPaperScissors) lose() {
	r.wins = rockPaperScissorsLost
	r.state = rockPaperScissorsOver
	r.owner.escrow.stake(nil)
}

// The certificate waits in the escrow from the first win on, so a save made during the game already counts it.
func (r *RockPaperScissors) stakeCertificate() {
	if int(r.wins) > len(r.terms.Certificates) {
		return
	}
	certificate, err := NewItem(r.terms.Certificates[r.wins-1], 1, r.owner.gameWorld)
	if err != nil {
		log.Printf("rock paper scissors: character=%d wins=%d: %v", r.owner.GetID(), r.wins, err)
		return
	}
	r.owner.escrow.stake(certificate)
}

func (r *RockPaperScissors) takeCertificate() {
	if r.wins <= 0 || int(r.wins) > len(r.terms.Certificates) {
		return
	}
	if r.owner.escrow.restore() {
		r.owner.listener.OnShowItemGain(r.owner, r.terms.Certificates[r.wins-1], 1, constant.ShowItemGainTypeChat)
	}
}

func (r *RockPaperScissors) endWithoutHost() bool {
	if r.terms.Host == nil || r.owner.GetMap().HasNpc(r.terms.Host) {
		return false
	}
	r.owner.dialog.CloseRockPaperScissors()
	r.owner.listener.OnMessage(r.owner, constant.MsgPinkText, "가위바위보 상대가 떠나 더 이상 도전할 수 없습니다.")
	return true
}

func (r *RockPaperScissors) Continue() {
	if r.state != rockPaperScissorsWon {
		return
	}
	r.state = rockPaperScissorsChoosing
	r.owner.listener.OnRockPaperScissorsMode(r.owner, pconst.RockPaperScissorsNextRound)
}

func (r *RockPaperScissors) Retry() {
	if r.state != rockPaperScissorsOver || r.endWithoutHost() {
		return
	}
	r.takeCertificate()
	r.reset(pconst.RockPaperScissorsReset)
}

// Refuse puts the game back to its first screen and tells the player what is missing to take part.
func (r *RockPaperScissors) Refuse(lackMeso bool) {
	if lackMeso {
		r.reset(pconst.RockPaperScissorsLackMeso)
		return
	}
	r.reset(pconst.RockPaperScissorsEtcFull)
}

func (r *RockPaperScissors) reset(mode pconst.RockPaperScissorsMode) {
	r.state = rockPaperScissorsReady
	r.wins = 0
	r.owner.listener.OnRockPaperScissorsMode(r.owner, mode)
}
