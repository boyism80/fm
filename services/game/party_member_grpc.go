package game

import (
	"github.com/boyism80/fm/maple/constant"
	internal "github.com/boyism80/fm/protocol/protobuf/gengo/fminternal"
)

func PartyMemberFromProto(pb *internal.PartyMember) *PartyMember {
	if pb == nil {
		return nil
	}
	m := &PartyMember{
		worldID:       pb.GetWorldId(),
		characterID:   pb.GetCharacterId(),
		characterName: pb.GetCharacterName(),
		level:         pb.GetLevel(),
		classID:       pb.GetClassId(),
		mapID:         pb.GetMapId(),
	}
	if pb.ChannelIndex != nil {
		c := pb.GetChannelIndex()
		m.channelIndex = &c
	}
	m.door = PartyDoorFromProto(pb.GetDoor())
	return m
}

func (m *PartyMember) BuildRPC() *internal.PartyMember {
	if m == nil {
		return nil
	}
	pm := &internal.PartyMember{
		WorldId:       m.worldID,
		CharacterId:   m.characterID,
		CharacterName: m.characterName,
		Level:         m.level,
		ClassId:       m.classID,
		MapId:         m.mapID,
	}
	if m.channelIndex != nil {
		c := *m.channelIndex
		pm.ChannelIndex = &c
	}
	pm.Door = m.door.BuildRPC()
	return pm
}

func PartyMemberFromCharacter(ch *Character, worldID uint32, channelID int32) *PartyMember {
	if ch == nil {
		return nil
	}
	mapID := uint32(0)
	if m := ch.GetMap(); m != nil {
		mapID = m.TemplateID()
	}
	m := &PartyMember{
		worldID:       worldID,
		characterID:   ch.GetID(),
		characterName: ch.GetName(),
		level:         uint32(ch.GetLevel()),
		classID:       uint32(ch.class),
		mapID:         mapID,
	}
	if channelID >= 0 {
		ci := channelID
		m.channelIndex = &ci
	}
	if door := ch.doors.Find(constant.SkillMysticDoor); door != nil {
		if pb := door.BuildRPC(); pb != nil {
			m.door = PartyDoorFromProto(pb)
		}
	}
	return m
}
