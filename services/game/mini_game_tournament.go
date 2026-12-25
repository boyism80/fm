package game

import (
	"errors"

	"github.com/boyism80/fm/maple/constant"
	pconst "github.com/boyism80/fm/protocol/constant"
)

var ErrTournamentSeat = errors.New("a player cannot take a seat")

// TournamentMatch is one game of a tournament: Round is the number of players left in it, 2 in the final.
// The state machine of the map gets Match back with the winner.
type TournamentMatch struct {
	Kind  uint8
	Piece uint8
	Round uint8
	Match int
}

func (g *MiniGame) Round() uint8 {
	return g.round
}

// CanSeat reports whether the client of ch opens a game room the server puts it in.
func (ch *Character) CanSeat() bool {
	return ch.IsAlive() && ch.dialog.canOpenWindow(nil)
}

// SeatMatch opens the room for both at once. The clients show the round by themselves and wait for StartMatches.
func (m *Map) SeatMatch(owner *Character, visitor *Character, match TournamentMatch) error {
	if owner == visitor || owner.GetMap() != m || visitor.GetMap() != m || !owner.CanSeat() || !visitor.CanSeat() {
		return ErrTournamentSeat
	}
	g := &MiniGame{
		kind:  match.Kind,
		piece: match.Piece,
		round: match.Round,
		match: match.Match,
		title: m.wz.Name,
		owner: owner,
	}
	g.objectCore.self = g
	g.position = owner.position
	g.Place()
	return g.Visit(visitor, "")
}

func (m *Map) matches() []*MiniGame {
	var games []*MiniGame
	for _, obj := range m.objects[constant.ObjectTypeMiniGame] {
		if g, ok := obj.(*MiniGame); ok && g.round > 0 {
			games = append(games, g)
		}
	}
	return games
}

func (m *Map) StartMatches() {
	for _, g := range m.matches() {
		if !g.playing {
			g.begin()
		}
	}
}

func (m *Map) DrawMatches() {
	for _, g := range m.matches() {
		g.finish(pconst.MiniGameTie, 0)
	}
}

func (g *MiniGame) finishMatch(outcome pconst.MiniGameOutcome, winner uint8) {
	m := g.onMap
	members := g.Members()
	for _, member := range members {
		member.listener.OnMiniGameOver(member, g, outcome, winner)
	}
	for slot, member := range members {
		member.miniRoom = nil
		member.listener.OnMiniRoomLeft(member, uint8(slot), pconst.MiniRoomLeaveMatchOver)
	}
	g.owner.listener.OnMiniRoomBalloon(g.owner, nil)
	m.RemoveMiniGame(g)

	winnerID := uint32(0)
	if outcome != pconst.MiniGameTie {
		winnerID = members[winner].GetID()
	}
	m.StateMachine().CallHook("on_match_over", g.match, int(winnerID))
}
