package wz

import (
	"time"

	"github.com/boyism80/fm/types"
)

// MobHpDisplay is who sees a mob's HP while it is hit, decided once at load as the original did.
type MobHpDisplay uint8

const (
	// MobHpDisplayNone shows no one: a boss without an HP tag, unless it is a party play mob, or a mob only mobs hurt.
	MobHpDisplayNone MobHpDisplay = iota
	// MobHpDisplayBossBar shows the boss HP bar near a boss with an HP tag.
	MobHpDisplayBossBar
	// MobHpDisplayAttacker shows the attacker the mob's small HP bar.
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

// BodyAt is the box the client hits the mob by, standing at pos: the lt/rb of its frame, drawn facing left and
// mirrored when it faces right (sub_5A9940 0x5A9D45, Mob_GetBodyRect 0x5A885F).
func (m *Mob) BodyAt(pos types.Point[int16], left bool) types.Rect[int32] {
	x, y := int32(pos.X), int32(pos.Y)
	if left {
		return types.Rect[int32]{Left: x + m.Body.Left, Top: y + m.Body.Top, Right: x + m.Body.Right, Bottom: y + m.Body.Bottom}
	}
	return types.Rect[int32]{Left: x - m.Body.Right, Top: y + m.Body.Top, Right: x - m.Body.Left, Bottom: y + m.Body.Bottom}
}
