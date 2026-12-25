package game

import (
	"context"
	"encoding/json"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/asynkron/protoactor-go/actor"
	"github.com/boyism80/fm/core"
	"github.com/boyism80/fm/core/async"
	"github.com/boyism80/fm/core/clock"
	"github.com/boyism80/fm/core/rpc"
	pconst "github.com/boyism80/fm/protocol/constant"
	internal "github.com/boyism80/fm/protocol/protobuf/gengo/fminternal"
)

const (
	claimDescriptionLimit = 1024
	// The client stops adding lines at 1600 bytes of its own encoding.
	claimChatLogLimit = 4096
	// The report windows of the client have this fee drawn in.
	claimFee = 1000
)

var defaultClaimWindow = ClaimWindow{Begin: 0, End: 24, Limit: 5}

// Claim is what a character reports about another. Only a report about chat has a chat log.
type Claim struct {
	Target      string
	Kind        pconst.ClaimKind
	Description string
	ChatLog     *string
}

type claimFileDetail struct {
	Meso    int32                      `json:"meso"`
	Request *internal.FileClaimRequest `json:"request"`
}

func (c Claim) valid() bool {
	if !c.Kind.Known() || c.Kind.AboutChat() != (c.ChatLog != nil) {
		return false
	}
	if strings.TrimSpace(c.Description) == "" || !storable(c.Description, claimDescriptionLimit) {
		return false
	}
	return c.ChatLog == nil || storable(*c.ChatLog, claimChatLogLimit)
}

// The database keeps no text with a zero character.
func storable(text string, limit int) bool {
	return len(text) <= limit && !strings.ContainsRune(text, 0)
}

// ClaimWindow is when characters can report others, in hours of the day, and how often each can.
type ClaimWindow struct {
	Begin uint8
	End   uint8
	Limit uint32
}

func (w ClaimWindow) contains(hour uint8) bool {
	if w.Begin < w.End {
		return w.Begin <= hour && hour < w.End
	}
	return w.Begin <= hour || hour < w.End
}

// ClaimSystem lets the characters of the channel report others while it is open.
type ClaimSystem struct {
	gw     GameWorld
	server *core.ServerCore
	client internal.InternalClient
	mu     sync.Mutex
	window ClaimWindow
	opened bool
}

func NewClaimSystem(gw GameWorld, server *core.ServerCore, conn *rpc.InternalConnection) *ClaimSystem {
	return &ClaimSystem{gw: gw, server: server, client: conn.Client, window: defaultClaimWindow, opened: true}
}

func (s *ClaimSystem) Start() error { return nil }
func (s *ClaimSystem) Stop()        {}

func (s *ClaimSystem) Open(window ClaimWindow) {
	s.change(window, true)
}

func (s *ClaimSystem) Close() {
	s.change(ClaimWindow{}, false)
}

func (s *ClaimSystem) change(window ClaimWindow, opened bool) {
	s.mu.Lock()
	s.window = window
	s.opened = opened
	s.mu.Unlock()
	for ch := range charactersOn(s.server) {
		ch.listener.OnClaimWindow(ch, window, opened)
	}
}

func (s *ClaimSystem) Window() (ClaimWindow, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.window, s.opened
}

// File keeps what the character reports for the operators and tells them how it went.
func (s *ClaimSystem) File(ctx actor.Context, ch *Character, claim Claim) {
	window, opened := s.Window()
	if !opened {
		ch.listener.OnClaimRefused(ch, pconst.ClaimResultUnavailable)
		return
	}
	if !window.contains(uint8(clock.Now().In(time.Local).Hour())) {
		ch.listener.OnClaimRefused(ch, pconst.ClaimResultWrongHour)
		return
	}
	if !ClientText(claim.Target).Valid(13) {
		ch.listener.OnClaimRefused(ch, pconst.ClaimResultWrongName)
		return
	}
	if !claim.valid() {
		ch.listener.OnClaimRefused(ch, pconst.ClaimResultTryLater)
		return
	}

	if !ch.inventory.RemoveMeso(claimFee) {
		ch.listener.OnClaimRefused(ch, pconst.ClaimResultLackMeso)
		return
	}

	detail := claimFileDetail{Meso: claimFee, Request: &internal.FileClaimRequest{
		WorldId:       s.gw.GetWorldID(),
		ChannelId:     uint32(s.gw.GetChannelID()),
		MapId:         ch.GetMap().GetMapID(),
		AccountId:     ch.accountID,
		CharacterId:   ch.GetID(),
		CharacterName: ch.GetName(),
		TargetName:    claim.Target,
		Kind:          uint32(claim.Kind),
		Description:   claim.Description,
		ChatLog:       claim.ChatLog,
		WeeklyLimit:   window.Limit,
	}}
	id := ch.unsettled.Add(internal.UnsettledType_UNSETTLED_TYPE_CLAIM_FILE, 0, detail)
	s.fileAsync(ctx, ch, id, detail).Do(func(reply *internal.FileClaimReply) error {
		s.closeFile(ch, id, detail, reply)
		switch reply.GetResult() {
		case internal.FileClaimResult_FILE_CLAIM_RESULT_OK:
			ch.listener.OnClaimAccepted(ch, true, reply.GetLeft())
		case internal.FileClaimResult_FILE_CLAIM_RESULT_TARGET_NOT_FOUND:
			ch.listener.OnClaimRefused(ch, pconst.ClaimResultWrongName)
		case internal.FileClaimResult_FILE_CLAIM_RESULT_LIMIT_REACHED:
			ch.listener.OnClaimRefused(ch, pconst.ClaimResultLimitReached)
		case internal.FileClaimResult_FILE_CLAIM_RESULT_FALSE_CLAIMANT:
			ch.listener.OnClaimRefused(ch, pconst.ClaimResultFalseClaimant)
		default:
			log.Printf("file claim: character=%d unknown result %v", ch.GetID(), reply.GetResult())
			ch.listener.OnClaimRefused(ch, pconst.ClaimResultTryLater)
		}
		return nil
	}).OnError(func(err error) {
		ch.unsettled.Find(id).inFlight = false
		ch.listener.OnClaimRefused(ch, pconst.ClaimResultTryLater)

		log.Printf("file claim: character=%d id=%d: %v", ch.GetID(), id, err)
	})
}

func (s *ClaimSystem) fileAsync(ctx actor.Context, ch *Character, id uint64, detail claimFileDetail) *async.Promise[*internal.FileClaimReply] {
	detail.Request.RequestId = id
	return async.NewTask(ctx, core.InternalRPCPerStepTimeout).Bind(ch).ThenRPC(func(c context.Context) (*internal.FileClaimReply, error) {
		return s.client.FileClaim(c, detail.Request)
	}, nil)
}

func (s *ClaimSystem) closeFile(ch *Character, id uint64, detail claimFileDetail, reply *internal.FileClaimReply) {
	ch.unsettled.Erase(id)
	if reply.GetResult() != internal.FileClaimResult_FILE_CLAIM_RESULT_OK {
		ch.inventory.AddMeso(detail.Meso)
	}
}

// SettleFile sends the report again under the same id, which files and charges it once.
func (s *ClaimSystem) SettleFile(ctx actor.Context, ch *Character, request *UnsettledRequest) {
	var detail claimFileDetail
	if err := json.Unmarshal([]byte(request.detail), &detail); err != nil {
		log.Printf("settle file claim: character=%d id=%d: %v", ch.GetID(), request.id, err)
		return
	}
	s.fileAsync(ctx, ch, request.id, detail).Do(func(reply *internal.FileClaimReply) error {
		s.closeFile(ch, request.id, detail, reply)
		return nil
	}).OnError(func(err error) {
		request.inFlight = false

		log.Printf("settle file claim: character=%d id=%d: %v", ch.GetID(), request.id, err)
	})
}
