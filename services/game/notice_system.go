package game

import (
	"iter"
	"sync/atomic"

	"github.com/boyism80/fm/core"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/protocol/response"
)

type characterClient interface {
	GetCharacter() *Character
}

func charactersOn(server *core.ServerCore) iter.Seq[*Character] {
	return func(yield func(*Character) bool) {
		for _, c := range server.Clients() {
			gameClient, ok := c.(characterClient)
			if !ok {
				continue
			}
			ch := gameClient.GetCharacter()
			if ch != nil && !yield(ch) {
				return
			}
		}
	}
}

type NoticeSystem struct {
	server *core.ServerCore
	muted  atomic.Bool
}

func NewNoticeSystem(server *core.ServerCore) *NoticeSystem {
	return &NoticeSystem{server: server}
}

func (s *NoticeSystem) Start() error { return nil }
func (s *NoticeSystem) Stop()        {}

func (s *NoticeSystem) NotifyAdmins(message string) {
	for ch := range charactersOn(s.server) {
		if !ch.HasRoleAtLeast(constant.RoleAdmin) {
			continue
		}
		ch.listener.OnNotice(ch, constant.MsgNotice, message, 0, false)
	}
}

func (s *NoticeSystem) BroadcastNotice(messageType constant.ServerMessageType, message string, channel int, ear bool) {
	for ch := range charactersOn(s.server) {
		ch.listener.OnNotice(ch, messageType, message, channel, ear)
	}
}

func (s *NoticeSystem) BroadcastMegaphone(megaphone *response.Megaphone) {
	for ch := range charactersOn(s.server) {
		ch.listener.OnMegaphone(ch, megaphone)
	}
}
