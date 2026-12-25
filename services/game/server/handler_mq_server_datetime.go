package server

import (
	"encoding/json"

	"github.com/asynkron/protoactor-go/actor"
	"github.com/boyism80/fm/core/clock"
	"github.com/boyism80/fm/services/game"
)

type globalMqServerDatetime struct{ gs *GameServer }

func (globalMqServerDatetime) New(gs *GameServer) *globalMqServerDatetime {
	return &globalMqServerDatetime{gs: gs}
}

func (*globalMqServerDatetime) EventType() string {
	return "server_datetime_changed"
}

func (h *globalMqServerDatetime) Handle(_ actor.Context, raw json.RawMessage) error {
	var payload struct {
		Reset    bool   `json:"reset"`
		Datetime string `json:"datetime"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil
	}
	if err := clock.SyncDateTime(payload.Reset, payload.Datetime); err != nil {
		return err
	}
	h.gs.systems.Get[*game.WeekdaySystem]().Refresh()
	return nil
}
