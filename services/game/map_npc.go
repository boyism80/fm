package game

import (
	"fmt"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/protocol/response"
)

func (m *Map) RemoveNpc(oid uint32) error {
	if m == nil {
		return fmt.Errorf("map is nil")
	}
	if m.objects[constant.ObjectTypeNpc] == nil {
		return fmt.Errorf("no npcs on map")
	}
	obj, ok := m.objects[constant.ObjectTypeNpc][oid]
	if !ok {
		return fmt.Errorf("npc %d not found on map", oid)
	}
	npc, ok := obj.(*Npc)
	if !ok || npc == nil {
		return fmt.Errorf("npc %d is not an npc", oid)
	}
	npc.ClearTimers()
	position := npc.GetPosition()
	m.sections.remove(npc)
	delete(m.objects[constant.ObjectTypeNpc], oid)
	m.releaseOID(oid)
	m.BroadcastNear(position, &response.NpcRemoveControl{OID: oid}, nil)
	m.BroadcastNear(position, &response.RemoveNpc{OID: oid}, nil)
	return nil
}

func (m *Map) RemoveRuntimeNpcs() {
	if m == nil || m.objects[constant.ObjectTypeNpc] == nil {
		return
	}
	oids := make([]uint32, 0)
	for oid, obj := range m.objects[constant.ObjectTypeNpc] {
		npc, ok := obj.(*Npc)
		if !ok || npc == nil || !npc.runtimeSpawn {
			continue
		}
		oids = append(oids, oid)
	}
	for _, oid := range oids {
		_ = m.RemoveNpc(oid)
	}
}

func (m *Map) PlacePlayerNpc(npc *PlayerNpc) {
	if m.NpcByTemplate(npc.NpcID) != nil {
		return
	}
	m.addNpc(npc.NpcID, npc.Position, npc)
}

func (m *Map) RemovePlayerNpc(npcID uint32) {
	for oid, obj := range m.GetNpcs() {
		if npc, ok := obj.(*Npc); ok && npc.player != nil && npc.player.NpcID == npcID {
			_ = m.RemoveNpc(oid)
			return
		}
	}
}

func (m *Map) HasNpc(npc *Npc) bool {
	return m != nil && m.objects[constant.ObjectTypeNpc][npc.oid] == Object(npc)
}

func (m *Map) NpcByTemplate(npcID uint32) *Npc {
	if m == nil {
		return nil
	}
	for _, obj := range m.GetNpcs() {
		npc, ok := obj.(*Npc)
		if !ok || npc == nil || npc.wz == nil || npc.wz.BaseSpawn == nil {
			continue
		}
		if npc.wz.BaseSpawn.ID == npcID {
			return npc
		}
	}
	return nil
}
