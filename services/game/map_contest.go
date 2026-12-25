package game

import (
	"errors"

	"github.com/boyism80/fm/protocol/response"
)

var ErrTournamentTable = errors.New("a tournament round has too many players")

func (m *Map) ShowArenaScores(scores []response.ArenaScore) {
	m.listener.OnArenaScores(m, scores)
}

func (m *Map) ShowArenaResult() {
	m.listener.OnArenaResult(m)
}

const tournamentNamedColumn = 2

// ShowTournamentTable takes the character ids of every round played so far, the 32 players first, and their names.
func (m *Map) ShowTournamentTable(rounds [][]uint32, names map[uint32]string) error {
	if len(rounds) > response.TournamentColumns {
		return ErrTournamentTable
	}
	table := &response.TournamentTable{Round: uint8(max(len(rounds)-1, 0))}
	for column, players := range rounds {
		if len(players) > response.TournamentPlayers>>column {
			return ErrTournamentTable
		}
		for row, characterID := range players {
			table.Players[row][column] = characterID
		}
	}
	for row := range table.Names {
		table.Names[row] = names[table.Players[row][tournamentNamedColumn]]
	}
	m.listener.OnTournamentTable(m, table)
	return nil
}

func (m *Map) ShowTournamentPrize(first uint32, second uint32) {
	m.listener.OnTournamentPrize(m, first, second)
}
