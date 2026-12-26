package game

import (
	"fmt"
	"log"
	"time"

	"github.com/boyism80/fm/core/luax"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/types"
)

const npcTimerLeaveKey = "npc:leave"

type Npc struct {
	objectCore
	wz           *wz.NpcSpawn
	runtimeSpawn bool
	hidden       bool
	player       *PlayerNpc
}

func (n *Npc) Player() *PlayerNpc {
	return n.player
}

func (n *Npc) GetObjectType() constant.ObjectType {
	return constant.ObjectTypeNpc
}

func (n *Npc) Is(typ constant.ObjectType) bool {
	return n.GetObjectType().Has(typ)
}

func (n *Npc) SendSpawnSyncToViewer(viewer *Character) {
	if n == nil || viewer == nil {
		return
	}
	npcDTO := n.BuildS2C()
	viewer.Send(&response.SpawnNpc{
		NPC:     npcDTO,
		Visible: !n.hidden,
	}, types.SEND_POLICY_ENCRYPT)
	if n.player != nil {
		viewer.Send(&response.PlayerNpc{NpcID: n.player.NpcID, Look: n.player.BuildS2C()}, types.SEND_POLICY_ENCRYPT)
	}
	viewer.Send(&response.NpcControl{
		NPC:     npcDTO,
		MiniMap: !n.hidden,
	}, types.SEND_POLICY_ENCRYPT)
}

func (n *Npc) SendDestroySyncToViewer(viewer *Character) {
	if n == nil || viewer == nil {
		return
	}
	viewer.Send(&response.NpcRemoveControl{OID: n.oid}, types.SEND_POLICY_ENCRYPT)
	viewer.Send(&response.RemoveNpc{OID: n.oid}, types.SEND_POLICY_ENCRYPT)
}

// LeaveAfter removes the NPC from its map after the delay and tells the whole channel. Removing it earlier cancels this.
func (n *Npc) LeaveAfter(delay time.Duration, notice string) {
	n.AddTimer(npcTimerLeaveKey, delay, false, func() {
		_ = n.GetMap().RemoveNpc(n.oid)
		n.gameWorld.Systems().Get[*NoticeSystem]().BroadcastNotice(constant.MsgNotice, notice, 0, false)
	})
}

func (n *Npc) Hidden() bool {
	return n.hidden
}

func (n *Npc) Show(visible bool) {
	if n.hidden == !visible {
		return
	}
	n.hidden = !visible
	n.Broadcast(&response.ShowNpc{OID: n.oid, Visible: visible}, nil)
}

// Hear answers what a character said next to the NPC. Every client that shows the words reports them on its own.
func (n *Npc) Hear(ch *Character, action string) {
	mapInstance := n.GetMap()
	if mapInstance == nil || n.player != nil {
		return
	}
	root := mapInstance.GetLuaRoot()
	if root == nil {
		return
	}
	thread, err := luax.NewThread(root, fmt.Sprintf("script/npc/%d.lua", n.wz.ID))
	if err != nil {
		return
	}
	if !luax.HasFunc(thread, "on_say") {
		luax.Close(thread)
		return
	}
	luax.SetConfiguration(thread, luax.Configuration{ActorPID: mapInstance.LogicActorPID()})
	luax.CallAsync(nil, root, thread, "on_say", ch, n, action).OnError(func(err error) {
		log.Printf("npc script on_say npc=%d: %v", n.wz.ID, err)
	})
}

func (n *Npc) ShowEffect(action string) {
	if n == nil || action == "" {
		return
	}
	n.Broadcast(&response.ShowNpcEffect{
		OID:    n.oid,
		Action: action,
	}, nil)
}
