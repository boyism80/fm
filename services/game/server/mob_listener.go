package server

import (
	"slices"
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/services/game"
)

type MobListenerImpl struct{}

func (l *MobListenerImpl) OnMobBuffApplied(mob *game.Mob, ent *game.MobBuff, addedReflections []int32, remaining time.Duration) {
	if mob == nil || ent == nil || len(ent.Values()) == 0 {
		return
	}
	buffTime := int16(32767)
	if remaining > 0 {
		sec := remaining / time.Second
		if sec < 32767 {
			buffTime = int16(sec)
		}
	}
	flags := make([]constant.MobBuffFlag, 0, len(ent.Values()))
	for f := range ent.Values() {
		flags = append(flags, f)
	}
	slices.Sort(flags)
	if len(addedReflections) > 0 {
		var mask int32
		entries := make([]response.ApplyMobBuffReflectEntry, 0, len(flags))
		for _, flag := range flags {
			mask |= int32(flag)
			entries = append(entries, response.ApplyMobBuffReflectEntry{
				X:        int16(ent.Values()[flag]),
				Reason:   ent.Reason(),
				BuffTime: buffTime,
			})
		}
		pkt := &response.ApplyMobBuffReflect{
			OID:         mob.GetOID(),
			StatusMask:  mask,
			Entries:     entries,
			Reflections: addedReflections,
			Delay:       0,
			StatusSize:  byte(len(flags)),
		}
		mob.Broadcast(pkt, nil)
		return
	}
	for _, flag := range flags {
		pkt := &response.ApplyMobBuff{
			OID:        mob.GetOID(),
			Status:     int32(flag),
			X:          int16(ent.Values()[flag]),
			Reason:     ent.Reason(),
			BuffTime:   buffTime,
			Delay:      0,
			StatusSize: 1,
		}
		mob.Broadcast(pkt, nil)
	}
}

func (l *MobListenerImpl) OnMobBuffCancelled(mob *game.Mob, buff constant.MobBuffFlag) {
	if mob == nil {
		return
	}
	pkt := &response.CancelMobBuff{
		OID:    mob.GetOID(),
		Status: int32(buff),
		Size:   1,
	}
	mob.Broadcast(pkt, nil)
}

func (l *MobListenerImpl) OnMobDamaged(mob *game.Mob, amount int32) {
	if mob == nil {
		return
	}
	pkt := &response.DamageMob{
		OID:     mob.GetOID(),
		Display: constant.MobDamageDisplayNormal,
		Damage:  amount,
	}
	mob.Broadcast(pkt, nil)
}

func (l *MobListenerImpl) OnMobAllyDamaged(mob *game.Mob, amount int32) {
	if mob == nil {
		return
	}
	pkt := &response.DamageMob{
		OID:     mob.GetOID(),
		Display: constant.MobDamageDisplayAllyShowHp,
		Damage:  amount,
		HP:      int32(mob.GetHp()),
		MaxHP:   int32(mob.GetMaxHp()),
	}
	mob.Broadcast(pkt, nil)
}

// The client of the controller showed the damage before it sent the attack. Without a controller nobody has seen it.
func (l *MobListenerImpl) OnMobAttackedByMob(mob *game.Mob, attacker *game.Mob, controller *game.Character, attack int8, damage uint32, left bool) {
	pkt := &response.MobAttackedByMob{
		OID:           mob.GetOID(),
		Attack:        attack,
		Damage:        damage,
		AttackerMobID: attacker.Wz().ID,
		Left:          left,
	}
	if controller == nil {
		mob.Broadcast(pkt, nil)
		return
	}
	controller.Broadcast(pkt, nil)
}

func (l *MobListenerImpl) OnShowBossHp(mob *game.Mob, clear bool) {
	if mob == nil {
		return
	}
	mapInstance := mob.GetMap()
	if mapInstance == nil {
		return
	}
	mapInstance.Broadcast(bossHp(mob, clear), nil)
}

func (l *MobListenerImpl) OnShowNearBossHp(mob *game.Mob, clear bool) {
	if mob == nil || mob.GetMap() == nil {
		return
	}
	mob.Broadcast(bossHp(mob, clear), nil)
}

func bossHp(mob *game.Mob, clear bool) *response.ShowBossHp {
	mobID := uint32(0)
	tagColor := uint8(0)
	tagBgColor := uint8(0)
	if mob.Wz() != nil {
		mobID = mob.Wz().ID
		tagColor = mob.Wz().HpTagColor
		tagBgColor = mob.Wz().HpTagBgColor
	}

	maxHpVal := mob.GetMaxHp()
	maxHp := int32(maxHpVal)
	if maxHpVal > 0x7fffffff {
		maxHp = 0x7fffffff
	}

	currentHp := int32(-1)
	if !clear {
		hp := mob.GetHp()
		if hp > 0x7fffffff {
			ratio := float64(hp) / float64(maxHpVal)
			currentHp = int32(ratio * float64(0x7fffffff))
		} else {
			currentHp = int32(hp)
		}
	}

	return &response.ShowBossHp{
		MobID:      mobID,
		CurrentHP:  currentHp,
		MaxHP:      maxHp,
		TagColor:   tagColor,
		TagBgColor: tagBgColor,
	}
}

func (l *MobListenerImpl) OnMobReleased(mob *game.Mob) {
	mob.Broadcast(&response.ReleaseMob{OID: mob.GetOID()}, nil)
}

func (l *MobListenerImpl) OnShowMobSkillEffect(mob *game.Mob, skill uint32, delay time.Duration) {
	mob.Broadcast(&response.ShowMobSkillEffect{
		OID:   mob.GetOID(),
		Skill: skill,
		Delay: uint16(delay / time.Millisecond),
	}, nil)
}

func (l *MobListenerImpl) OnShowMobSkillSpecial(mob *game.Mob, skill uint32) {
	mob.Broadcast(&response.ShowMobSkillSpecial{OID: mob.GetOID(), Skill: skill}, nil)
}
