package server

import (
	"encoding/json"
	"time"

	"github.com/asynkron/protoactor-go/actor"
	"github.com/boyism80/fm/services/game"
)

type chatBlockedMq struct{ gs *GameServer }

func (chatBlockedMq) New(gs *GameServer) *chatBlockedMq {
	return &chatBlockedMq{gs: gs}
}

func (*chatBlockedMq) EventType() string {
	return "chat_blocked"
}

func (h *chatBlockedMq) Handle(_ actor.Context, raw json.RawMessage) error {
	var payload struct {
		CharacterID            uint32 `json:"character_id"`
		ChatBlockedUntilUnixMs int64  `json:"chat_blocked_until_unix_ms"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil
	}
	var until time.Time
	if payload.ChatBlockedUntilUnixMs > 0 {
		until = time.UnixMilli(payload.ChatBlockedUntilUnixMs)
	}
	h.gs.systems.Get[*game.DispatchSystem]().SendToCharacter(nil, payload.CharacterID, &game.SetChatBlockedUntil{
		CharacterID: payload.CharacterID,
		Until:       until,
	})
	return nil
}
