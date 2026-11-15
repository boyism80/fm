package server

import (
	"fmt"

	"github.com/boyism80/fm/core"
	gameconst "github.com/boyism80/fm/maple/constant"
	pconst "github.com/boyism80/fm/protocol/constant"
	internal "github.com/boyism80/fm/protocol/protobuf/gengo/fminternal"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/services/game"
)

type GuildOperation struct {
	gs *GameServer
}

func (GuildOperation) New(gs *GameServer) *GuildOperation {
	return &GuildOperation{
		gs: gs,
	}
}

func (h *GuildOperation) Handle(ctx *core.ClientContext, req *request.GuildOperation) error {
	if ctx.ActorContext == nil {
		return fmt.Errorf("guild operation: actor context required")
	}

	ch := h.gs.character(ctx)
	if ch == nil {
		return nil
	}

	switch req.Operation {
	case pconst.GuildC2SCreate:
		return h.create(ctx, ch, req)
	case pconst.GuildC2SInvite:
		return h.invite(ctx, ch, req)
	case pconst.GuildC2SAcceptInvite:
		return h.acceptInvite(ctx, ch, req)
	case pconst.GuildC2SLeave:
		return h.leave(ctx, ch, req)
	case pconst.GuildC2SExpel:
		return h.expel(ctx, ch, req)
	case pconst.GuildC2SChangeRankTitles:
		return h.changeRankTitles(ctx, ch, req)
	case pconst.GuildC2SChangeMemberRank:
		return h.changeMemberRank(ctx, ch, req)
	case pconst.GuildC2SChangeEmblem:
		return h.changeEmblem(ctx, ch, req)
	case pconst.GuildC2SChangeNotice:
		return h.changeNotice(ctx, ch, req)
	default:
		return nil
	}
}

func (h *GuildOperation) create(ctx *core.ClientContext, ch *game.Character, req *request.GuildOperation) error {
	if _, inGuild := ch.Guild().ID(); inGuild {
		ch.Listener().OnGuildMessage(ch, pconst.GuildResponseAlreadyInGuild)
		return nil
	}
	mapInstance := ch.GetMap()
	if mapInstance == nil || mapInstance.Wz() == nil || uint32(mapInstance.Wz().ID) != gameconst.GuildEmblemMapID {
		ch.Listener().OnMessage(ch, gameconst.MsgPopup, gameconst.GuildCreateNotAllowedMessage)
		return nil
	}
	h.gs.systems.Get[*game.GuildSystem]().CreateAsync(ctx.ActorContext, ch, req.GuildName)
	return nil
}

func (h *GuildOperation) invite(ctx *core.ClientContext, ch *game.Character, req *request.GuildOperation) error {
	charID := ch.GetID()

	guildID, inGuild := ch.Guild().ID()
	g := h.gs.systems.Get[*game.GuildSystem]().Get(guildID)
	if !inGuild || g == nil || !g.CanInvite(charID) {
		return nil
	}
	targetName := req.TargetName
	if targetName == "" {
		return nil
	}
	targetID, ok := h.gs.systems.Get[*game.DispatchSystem]().FindCharacterID(targetName)
	if !ok || targetID == 0 {
		ch.Listener().OnGuildMessage(ch, pconst.GuildResponseNotInChannel)
		return nil
	}
	if mapInstance := ch.GetMap(); mapInstance != nil {
		if target := mapInstance.GetPlayer(targetID); target != nil {
			switch target.Guild().Invite(guildID, ch.GetName()) {
			case game.ErrGuildAlreadyJoined:
				ch.Listener().OnGuildMessage(ch, pconst.GuildResponseAlreadyInGuild)
			case game.ErrGuildInviteBusy:
				ch.Listener().OnMessage(ch, gameconst.MsgPinkText, gameconst.GuildInviteTargetBusyMessage)
			}
			return nil
		}
	}
	h.gs.systems.Get[*game.DispatchSystem]().SendToCharacter(nil, targetID, &game.InviteToGuild{
		CharacterID:        targetID,
		InviterCharacterID: charID,
		GuildID:            guildID,
		InviterName:        ch.GetName(),
	})
	return nil
}

func (h *GuildOperation) acceptInvite(ctx *core.ClientContext, ch *game.Character, req *request.GuildOperation) error {
	if req.GuildID == 0 || req.CharacterID != ch.GetID() {
		return nil
	}
	if ch.Guild().AcceptInvite(req.GuildID) != nil {
		return nil
	}
	h.gs.systems.Get[*game.GuildSystem]().AcceptInviteAsync(ctx.ActorContext, ch, req.GuildID)
	return nil
}

func (h *GuildOperation) leave(ctx *core.ClientContext, ch *game.Character, req *request.GuildOperation) error {
	if req.CharacterID != ch.GetID() || req.CharacterName != ch.GetName() {
		return nil
	}
	if _, inGuild := ch.Guild().ID(); !inGuild {
		return nil
	}
	h.gs.systems.Get[*game.GuildSystem]().LeaveAsync(ctx.ActorContext, ch)
	return nil
}

// The changes below leave who may make them to internal, which checks the latest rows under its lock.
func (h *GuildOperation) expel(ctx *core.ClientContext, ch *game.Character, req *request.GuildOperation) error {
	if _, inGuild := ch.Guild().ID(); !inGuild || req.CharacterID == 0 {
		return nil
	}
	h.gs.systems.Get[*game.GuildSystem]().ExpelAsync(ctx.ActorContext, ch, req.CharacterID)
	return nil
}

func (h *GuildOperation) changeRankTitles(ctx *core.ClientContext, ch *game.Character, req *request.GuildOperation) error {
	if _, inGuild := ch.Guild().ID(); !inGuild {
		return nil
	}
	h.gs.systems.Get[*game.GuildSystem]().ChangeRankTitlesAsync(ctx.ActorContext, ch, req.RankTitles[:])
	return nil
}

func (h *GuildOperation) changeMemberRank(ctx *core.ClientContext, ch *game.Character, req *request.GuildOperation) error {
	if _, inGuild := ch.Guild().ID(); !inGuild || req.CharacterID == 0 {
		return nil
	}
	h.gs.systems.Get[*game.GuildSystem]().ChangeMemberRankAsync(ctx.ActorContext, ch, req.CharacterID, internal.GuildMemberRank(req.NewMemberRank))
	return nil
}

func (h *GuildOperation) changeEmblem(ctx *core.ClientContext, ch *game.Character, req *request.GuildOperation) error {
	mapInstance := ch.GetMap()
	if mapInstance == nil || mapInstance.Wz() == nil || uint32(mapInstance.Wz().ID) != gameconst.GuildEmblemMapID {
		return nil
	}
	logo := game.NewGuildLogo(uint32(req.Logo), uint32(req.LogoColor), uint32(req.LogoBG), uint32(req.LogoBGColor))
	h.gs.systems.Get[*game.GuildSystem]().ChangeEmblemAsync(ctx.ActorContext, ch, logo)
	return nil
}

func (h *GuildOperation) changeNotice(ctx *core.ClientContext, ch *game.Character, req *request.GuildOperation) error {
	if _, inGuild := ch.Guild().ID(); !inGuild {
		return nil
	}
	h.gs.systems.Get[*game.GuildSystem]().ChangeNoticeAsync(ctx.ActorContext, ch, req.Notice)
	return nil
}
