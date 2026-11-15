package server

import (
	"encoding/json"
	"log"

	"github.com/asynkron/protoactor-go/actor"
	"github.com/boyism80/fm/services/game"
)

type buddyMqUpdate struct {
	gs *GameServer
}

func (buddyMqUpdate) New(gs *GameServer) *buddyMqUpdate {
	return &buddyMqUpdate{gs: gs}
}

func (*buddyMqUpdate) EventType() string {
	return "list_update"
}

func (h *buddyMqUpdate) Handle(_ actor.Context, raw json.RawMessage) error {
	gs := h.gs
	if gs == nil {
		return nil
	}
	var payload struct {
		NotifyCharacterIDs []uint32 `json:"notify_character_ids"`
		Entries            []struct {
			CharacterID  uint32 `json:"character_id"`
			Name         string `json:"name"`
			GroupName    string `json:"group_name"`
			Pending      bool   `json:"pending"`
			ChannelIndex int32  `json:"channel_index"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		log.Printf("buddy consumer: list_update JSON: %v", err)
		return nil
	}
	if len(payload.NotifyCharacterIDs) == 0 || len(payload.Entries) == 0 {
		return nil
	}
	entries := make([]game.BuddyListEntry, 0, len(payload.Entries))
	for _, row := range payload.Entries {
		entries = append(entries, game.NewBuddyListEntry(row.CharacterID, row.Name, row.GroupName, row.Pending, row.ChannelIndex))
	}
	for _, recipientID := range payload.NotifyCharacterIDs {
		if recipientID == 0 {
			continue
		}
		if !gs.systems.Get[*game.DispatchSystem]().Exists(recipientID) {
			continue
		}
		gs.systems.Get[*game.DispatchSystem]().Visit(recipientID, func(_ actor.Context, ch *game.Character) {
			if ch == nil {
				return
			}
			for _, entry := range entries {
				ch.Buddies().Put(entry)
			}
		})
	}
	return nil
}
