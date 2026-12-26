package server

import (
	"context"
	"fmt"
	"log"

	"github.com/boyism80/fm/core"
	"github.com/boyism80/fm/core/async"
	"github.com/boyism80/fm/core/rpc"
	"github.com/boyism80/fm/protocol/dto"
	internal "github.com/boyism80/fm/protocol/protobuf/gengo/fminternal"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/services/login"
	"github.com/boyism80/fm/types"
)

type CharacterList struct {
	ls *LoginServer
}

func (CharacterList) New(ls *LoginServer) *CharacterList {
	return &CharacterList{
		ls: ls,
	}
}

func (h *CharacterList) Handle(ctx *core.ClientContext, req *request.CharacterList) error {
	log.Printf("Character list packet received from %s - Server: %d, Channel: %d",
		ctx.Client.GetConnection().RemoteAddr(), req.Server, req.Channel)

	loginClient := ctx.Client.(*login.LoginClient)
	worldId := uint32(req.Server)
	loginClient.SetWorldId(worldId)
	loginClient.SetChannelId(req.Channel)
	accountId := loginClient.GetAccountId()
	if accountId == 0 {
		charListResp := &response.CharacterList{Characters: nil, SlotCount: 6}
		return ctx.Client.Send(charListResp, types.SEND_POLICY_ENCRYPT)
	}

	reqMsg := &internal.GetCharacterListRequest{
		AccountId: accountId,
		WorldId:   worldId,
	}

	sendCharListFallback := true
	promise := async.NewTask(ctx.ActorContext, core.InternalRPCPerStepTimeout)
	promise.ThenRPC(func(c context.Context) (*internal.GetGameChannelStatusReply, error) {
		return h.ls.systems.Get[*rpc.InternalConnection]().Client.GetGameChannelStatus(c, &internal.GetGameChannelStatusRequest{
			WorldId:   worldId,
			ChannelId: uint32(req.Channel),
		})
	}, func(statusReply *internal.GetGameChannelStatusReply) error {
		if statusReply == nil || !statusReply.GetAlive() {
			sendCharListFallback = false
			_ = ctx.Client.Send(&response.LoginFailed{Reason: response.LoginFailedReasonTooManyConnections}, types.SEND_POLICY_ENCRYPT)
			return fmt.Errorf("game channel not alive (world=%d channel=%d)", worldId, req.Channel)
		}
		if statusReply.GetChannelFull() {
			sendCharListFallback = false
			_ = ctx.Client.Send(&response.LoginFailed{Reason: response.LoginFailedReasonTooManyConnections}, types.SEND_POLICY_ENCRYPT)
			return fmt.Errorf("game channel at capacity (world=%d channel=%d)", worldId, req.Channel)
		}
		return nil
	})
	promise.ThenRPC(func(c context.Context) (*internal.GetCharacterListReply, error) {
		return h.ls.systems.Get[*rpc.InternalConnection]().Client.GetCharacterList(c, reqMsg)
	}, func(reply *internal.GetCharacterListReply) error {
		return h.sendCharacterList(ctx, reply)
	})
	promise.OnError(func(err error) {
		log.Printf("CharacterList (async): %v", err)
		if !sendCharListFallback {
			return
		}
		charListResp := &response.CharacterList{Characters: nil, SlotCount: 6}
		_ = ctx.Client.Send(charListResp, types.SEND_POLICY_ENCRYPT)
	})
	return nil
}

func (h *CharacterList) sendCharacterList(ctx *core.ClientContext, reply *internal.GetCharacterListReply) error {
	characters := make([]dto.Character, 0, len(reply.Characters))
	for _, ov := range reply.Characters {
		characters = append(characters, characterFromProto(ov))
	}

	charListResp := &response.CharacterList{
		Characters:        characters,
		SlotCount:         reply.SlotCount,
		HasSecondPassword: reply.HasSecondPassword,
		ChecksCreation:    h.ls.config.CreateNumberPrompt,
	}
	return ctx.Client.Send(charListResp, types.SEND_POLICY_ENCRYPT)
}

func characterFromProto(ov *internal.CharacterOverview) dto.Character {
	baseLooks := make(map[int8]uint32)
	for k, v := range ov.BaseLooks {
		baseLooks[int8(k)] = v
	}
	overlays := make(map[int8]uint32)
	for k, v := range ov.Overlays {
		overlays[int8(k)] = v
	}
	return dto.Character{
		ID:            ov.CharacterId,
		Name:          ov.Name,
		Gender:        uint8(ov.Gender),
		SkinColor:     uint8(ov.SkinColor),
		Face:          ov.Face,
		Hair:          ov.Hair,
		Level:         uint8(ov.Level),
		Class:         uint16(ov.ClassId),
		Str:           uint16(ov.Str),
		Dex:           uint16(ov.Dex),
		Int:           uint16(ov.IntStat),
		Luk:           uint16(ov.Luk),
		Hp:            uint16(ov.Hp),
		MaxHp:         uint16(ov.MaxHp),
		Mp:            uint16(ov.Mp),
		MaxMp:         uint16(ov.MaxMp),
		AbilityPoint:  uint16(ov.AbilityPoint),
		SkillPoint:    uint16(ov.SkillPoint),
		Exp:           ov.Exp,
		Population:    int16(ov.Population),
		Map:           ov.MapId,
		SpawnPoint:    uint8(ov.SpawnPoint),
		Rank:          uint32(ov.Rank),
		RankDiff:      ov.RankDiff,
		ClassRank:     uint32(ov.ClassRank),
		ClassRankDiff: ov.ClassRankDiff,
		BaseLooks:     baseLooks,
		Overlays:      overlays,
		Weapon:        ov.CashWeapon,
	}
}
