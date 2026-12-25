package wz

import (
	"time"

	"github.com/boyism80/fm/types"
)

type MobHpDisplay uint8

const (
	MobHpDisplayNone MobHpDisplay = iota
	MobHpDisplayBossBar
	MobHpDisplayAttacker
)

type Mob struct {
	ID                    uint32
	BodyAttack            int
	Level                 uint8
	MaxHP                 int
	MaxMP                 int
	MPRecovery            int
	Speed                 int16
	FlySpeed              int16
	PADamage              int
	PDDamage              int
	MADamage              int
	MDDamage              int
	ACC                   int
	EVA                   int
	EXP                   uint32
	Undead                bool
	Pushed                int
	Boss                  bool
	PartyBonus            bool
	NoDoom                bool
	FfaLoot               bool
	ExplosiveReward       bool
	FS                    float32
	SummonType            uint8
	MobType               uint8
	Link                  string
	ElemResist            map[string]int
	Skills                []MobSkillSlot
	Attacks               []MobAttack
	Banish                *MobBanish
	Revives               []uint32
	Buff                  uint32
	RemoveAfter           int
	HasSelfDestruction    bool
	SelfDestructionAction int8
	SelfDestructionHP     int
	HpTagColor            uint8
	HpTagBgColor          uint8
	HpDisplay             MobHpDisplay
	DropItemPeriod        int
	DamagedByMob          bool
	Invincible            bool
	FirstAttack           bool
	FixedDamage           int
	OnlyNormalAttack      bool
	DamagedBySkills       []uint32
	CP                    int
	Point                 int

	Mobile bool
	Fly    bool
	Hits   []int
	Die    time.Duration
	Body   types.Rect[int32]
	// OriginX is how far the image of that frame reaches behind the mob's position: its origin's x
	// (Mob_GetFrameOriginX 0x5A8B74).
	OriginX int32
}

func (m *Mob) BodyAt(pos types.Point[int16], left bool) types.Rect[int32] {
	x, y := int32(pos.X), int32(pos.Y)
	if left {
		return types.Rect[int32]{Left: x + m.Body.Left, Top: y + m.Body.Top, Right: x + m.Body.Right, Bottom: y + m.Body.Bottom}
	}
	return types.Rect[int32]{Left: x - m.Body.Right, Top: y + m.Body.Top, Right: x - m.Body.Left, Bottom: y + m.Body.Bottom}
}
