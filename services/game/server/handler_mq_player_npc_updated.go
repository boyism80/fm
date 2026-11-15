package server

import (
	"encoding/json"
	"log"

	"github.com/asynkron/protoactor-go/actor"
	internal "github.com/boyism80/fm/protocol/protobuf/gengo/fminternal"
	"github.com/boyism80/fm/services/game"
	"google.golang.org/protobuf/encoding/protojson"
)

type playerNpcMqUpdated struct{ gs *GameServer }

func (playerNpcMqUpdated) New(gs *GameServer) *playerNpcMqUpdated {
	return &playerNpcMqUpdated{gs: gs}
}

func (*playerNpcMqUpdated) EventType() string {
	return "player_npc_updated"
}

func (h *playerNpcMqUpdated) Handle(_ actor.Context, raw json.RawMessage) error {
	npc := &internal.PlayerNpc{}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(raw, npc); err != nil {
		// Row payloads use snake_case field names from the repository.
		var row struct {
			NpcID       uint32 `json:"npc_id"`
			CharacterID uint32 `json:"character_id"`
			Name        string `json:"name"`
			Gender      uint32 `json:"gender"`
			Skin        uint32 `json:"skin"`
			Face        uint32 `json:"face"`
			Hair        uint32 `json:"hair"`
			Equips      []struct {
				Slot   int32  `json:"slot"`
				ItemID uint32 `json:"item_id"`
			} `json:"equips"`
			MapID uint32 `json:"map_id"`
			X     int32  `json:"x"`
			Y     int32  `json:"y"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			log.Printf("playerNpcMqUpdated: %v", err)
			return nil
		}
		equips := make([]*internal.PlayerNpcEquip, 0, len(row.Equips))
		for _, equip := range row.Equips {
			equips = append(equips, &internal.PlayerNpcEquip{Slot: equip.Slot, ItemId: equip.ItemID})
		}
		npc = &internal.PlayerNpc{
			NpcId:       row.NpcID,
			CharacterId: row.CharacterID,
			Name:        row.Name,
			Gender:      row.Gender,
			Skin:        row.Skin,
			Face:        row.Face,
			Hair:        row.Hair,
			Equips:      equips,
			MapId:       row.MapID,
			X:           row.X,
			Y:           row.Y,
		}
	}
	h.gs.systems.Get[*game.PlayerNpcSystem]().Replace(game.NewPlayerNpcFromInternalProto(npc))
	return nil
}
