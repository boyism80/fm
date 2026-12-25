package game

import (
	"github.com/boyism80/fm/protocol/response"
)

func (m *Map) ShowArenaScores(scores []response.ArenaScore) {
	m.listener.OnArenaScores(m, scores)
}

func (m *Map) ShowArenaResult() {
	m.listener.OnArenaResult(m)
}
