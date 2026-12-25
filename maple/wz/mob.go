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
	LostItems             []LostItem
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

	Mobile  bool
	Fly     bool
	NoFlip  bool
	Hits    []int
	Die     time.Duration
	Body    types.Rect[int32]
	OriginX int32
}

// LostItem is what a character hit by the mob's attack drops: up to Count of the item, with a chance of Prob percent.
type LostItem struct {
	ItemID uint32
	Prob   int
	Count  uint16
}

func (m *Mob) BodyAt(pos types.Point[int16], left bool) types.Rect[int32] {
	return faced(m.Body, pos, left)
}

// TouchAt is the box a mob at pos touches a character by: its body drawn in 25 px on each side, 30 from the top and 10
// from the bottom, as far as its middle (MobPool_FindTouching 0x5B8B11).
func (m *Mob) TouchAt(pos types.Point[int16], left bool) types.Rect[int32] {
	r := m.BodyAt(pos, left)
	if r.Left >= r.Right || r.Top >= r.Bottom {
		return types.Rect[int32]{}
	}
	x, y := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
	return types.Rect[int32]{Left: min(r.Left+25, x-1), Top: min(r.Top+30, y-1), Right: max(r.Right-25, x+1), Bottom: max(r.Bottom-10, y+1)}
}
