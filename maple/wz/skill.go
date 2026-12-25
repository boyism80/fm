package wz

import (
	"math"
	"slices"
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/types"
)

type SkillLevelData struct {
	MPCon          int
	HPCon          int
	MoneyCon       int
	ItemCon        int
	ItemConNo      int
	ItemConsume    int
	BulletConsume  int
	BulletCount    int
	Damage         int
	DamagePC       int
	FixDamage      int
	CriticalDamage int
	AttackCount    int
	MobCount       int
	PAD            int
	MAD            int
	PDD            int
	MDD            int
	EVA            int
	ACC            int
	STR            int
	HP             int
	MP             int
	Jump           int
	Speed          int
	Mastery        int
	Prop           int
	Range          int
	Time           time.Duration
	Cooldown       time.Duration
	Morph          int
	X              int
	Y              int
	Z              int
	LT             types.Vector2[int32]
	RB             types.Vector2[int32]
	HS             string
	Action         string
}

func (ld *SkillLevelData) Hits() int {
	return max(ld.AttackCount, 1) * max(ld.BulletCount, 1)
}

func (ld *SkillLevelData) ComboPercent(level, orbs int, finisher bool) float64 {
	d, l := float64(ld.Damage), float64(level)
	if finisher {
		if orbs >= 2 && orbs <= 5 {
			return d + math.Trunc([]float64{24, 64, 120, 184}[orbs-2]*(l-1)/29) + []float64{6, 16, 30, 46}[orbs-2]
		}
		if orbs >= 6 && orbs <= 10 {
			return d + []float64{250, 270, 290, 305, 320}[orbs-6]
		}
	}
	if orbs == 1 {
		return d
	}
	if orbs >= 2 && orbs <= 5 {
		return d + math.Trunc(5*float64(orbs-1)*(l-1)/29)
	}
	if orbs >= 6 && orbs <= 10 {
		return d + []float64{24, 28, 32, 36, 40}[orbs-6]
	}
	if orbs < 0 {
		return 0
	}
	return 100
}

func (ld *SkillLevelData) StatBuffs() map[constant.BuffFlag]int32 {
	out := map[constant.BuffFlag]int32{}
	for flag, value := range map[constant.BuffFlag]int{
		constant.BuffFlagWeaponAtk: ld.PAD,
		constant.BuffFlagWeaponDef: ld.PDD,
		constant.BuffFlagMagicAtk:  ld.MAD,
		constant.BuffFlagMagicDef:  ld.MDD,
		constant.BuffFlagAcc:       ld.ACC,
		constant.BuffFlagAvoid:     ld.EVA,
		constant.BuffFlagSpeed:     ld.Speed,
		constant.BuffFlagJump:      ld.Jump,
	} {
		if value != 0 {
			out[flag] = int32(value)
		}
	}
	return out
}

// WZ lt/rb describe the area while facing left; facing right mirrors it. Range widens the front.
func (ld *SkillLevelData) Area(x, y int32, facingLeft bool) types.Rect[int32] {
	r := int32(ld.Range)
	if ld.LT == (types.Vector2[int32]{}) && ld.RB == (types.Vector2[int32]{}) {
		if facingLeft {
			return types.Rect[int32]{Left: x - 200 - r, Top: y - 100 - r, Right: x, Bottom: y + 100}
		}
		return types.Rect[int32]{Left: x, Top: y - 100 - r, Right: x + 200 + r, Bottom: y + 100}
	}
	if facingLeft {
		return types.Rect[int32]{Left: x + ld.LT.X - r, Top: y + ld.LT.Y, Right: x + ld.RB.X, Bottom: y + ld.RB.Y}
	}
	return types.Rect[int32]{Left: x - ld.RB.X, Top: y + ld.LT.Y, Right: x - ld.LT.X + r, Bottom: y + ld.RB.Y}
}

type Skill struct {
	ID                 uint32
	Class              constant.ClassType
	MaxLevel           int
	MasterLevel        int
	Invisible          bool
	TimeLimited        bool
	CombatOrders       bool
	Charge             bool
	Prepare            string
	PartyArea          bool
	Projectile         bool
	Passive            bool
	Melee              bool
	Meso               bool
	Actions            []string
	Weapon             int
	ElemAttr           string
	MobSkill           bool
	LevelData          map[int]*SkillLevelData
	RequiredSkills     map[uint32]int
	FinalAttacks       map[uint32][]int
	FinalAttack        bool
	FinalActions       bool
	SummonMobCount     int
	SummonLT, SummonRB types.Vector2[int32]
	SummonSP           types.Vector2[int32]
	SummonRange        int

	ManualCooldown bool
	ExtraElement   string
	Dojo           bool
	FullHolySymbol bool
	FollowUpAttack bool

	Beginner      bool
	FourthClass   bool
	Distributable bool
	Attack        bool
}

var meleeSkills = []int{
	1009, 1001004, 1001005, 1111008, 1121008, 1221011, 1311001, 1311002, 1311003, 1311004, 3101003, 3201003, 4001334,
	4121008, 4201004, 4201005, 4211002, 4211004, 4221001, 4221007, 5001001, 5001002, 5101002, 5101003, 5111002,
	5111004, 5111006, 5121001, 5121004, 5121005, 5121007, 5201004, 5221003, 10001009, 11001002, 11001003, 11111004,
	11111006, 15001001, 15001002, 15101005, 15111001, 15111003, 15111004,
}

// FitsWeapon reports whether a character holding a weapon of this type may use the skill, as the client checks it
// (0x63AAA5): by the skill's WZ weapon, any when it has none, but for knuckle and Cygnus skills it names itself, and
// a charge goes on a sword or on a blunt weapon by its own (Skill_Dispatch 0x7BB304).
func (s *Skill) FitsWeapon(weaponType int) bool {
	switch s.ID {
	case 1211003, 1211005, 1211007, 1221003:
		return weaponType == 30 || weaponType == 40
	case 1211004, 1211006, 1211008, 1221004:
		return weaponType == 32 || weaponType == 42
	case 5001001, 15001001:
		return weaponType == 39 || weaponType == 48 || weaponType == 49
	case 5101002, 5101003, 5101004, 5111002, 5111006, 5121001, 5121002, 5121004, 5121005, 5121007,
		15101003, 15101005, 15111003, 15111004:
		return weaponType == 39 || weaponType == 48
	case 11101004, 11111006:
		return weaponType == 30 || weaponType == 40
	case 12101006, 12111005, 12111006:
		return weaponType == 37 || weaponType == 38
	}
	return s.Weapon == 0 || s.Weapon == weaponType
}

type SkillState int

const (
	SkillStateAny SkillState = iota
	SkillStateMorph
	SkillStateSuperMorph
	SkillStateCombo
	SkillStateFullEnergy
	SkillStateCharge
	SkillStateBattleship
	SkillStateDarkSight
)

func (s *Skill) State() SkillState {
	switch s.ID {
	case 5111006, 15111003:
		return SkillStateMorph
	case 5121004, 5121005:
		return SkillStateSuperMorph
	case 1111003, 1111004, 1111005, 1111006, 11111002, 11111003:
		return SkillStateCombo
	case 5111002, 5111004, 15101005, 15111001:
		return SkillStateFullEnergy
	case 1211002:
		return SkillStateCharge
	case 5221007, 5221008:
		return SkillStateBattleship
	case 4221001:
		return SkillStateDarkSight
	}
	return SkillStateAny
}

func (s *Skill) Hideable() bool {
	return s.ID == 4221001
}

func (s *Skill) Unhides() bool {
	return s.ID == 4221001
}

var morphSkills = []uint32{
	5121004, 5111006, 15111003, 5121005, 5101006, 15101002, 5121000, 5121009, 15111005, 5121010, 5121008, 5111002,
	15101005, 5111004, 15111001, 15001004, 15101006, 15111006,
}

func (s *Skill) Morphable() bool {
	return slices.Contains(morphSkills, s.ID)
}

var ridingSkills = []uint32{
	1004, 10001004, 5201002, 5201003, 5211001, 5211002, 5211004, 5211005, 5220002, 5221000, 5221007, 5221008, 5221010,
}

func (s *Skill) Rideable() bool {
	return slices.Contains(ridingSkills, s.ID)
}

var SkillStates = []SkillState{SkillStateMorph, SkillStateSuperMorph, SkillStateCombo, SkillStateFullEnergy, SkillStateCharge, SkillStateBattleship, SkillStateDarkSight}

func (st SkillState) Lets(s *Skill) bool {
	switch st {
	case SkillStateMorph, SkillStateSuperMorph:
		return s.Morphable()
	case SkillStateBattleship:
		return s.Rideable()
	case SkillStateDarkSight:
		return s.Hideable()
	}
	return true
}

func (s *Skill) GivesState() bool {
	return slices.ContainsFunc(SkillStates, func(st SkillState) bool { return slices.Contains(st.Sources(), s.ID) })
}

func (st SkillState) Breaks() bool {
	return st == SkillStateBattleship
}

func (st SkillState) Sources() []uint32 {
	switch st {
	case SkillStateMorph:
		return []uint32{5111005, 5121003, 15111002}
	case SkillStateSuperMorph:
		return []uint32{5121003}
	case SkillStateCombo:
		return []uint32{1111002, 11111001}
	case SkillStateFullEnergy:
		return []uint32{5110001, 15100004}
	case SkillStateCharge:
		return []uint32{1211003, 1211004, 1211005, 1211006, 1211007, 1211008, 1221003, 1221004}
	case SkillStateBattleship:
		return []uint32{5221006}
	case SkillStateDarkSight:
		return []uint32{4001003, 14001003}
	}
	return nil
}

func (s *Skill) DefaultMasterLevel() int {
	if s.MasterLevel > 0 {
		return s.MasterLevel
	}
	if s.FourthClass {
		return 0
	}
	return s.MaxLevel
}

func (s *Skill) LearnableBy(class constant.ClassType) bool {
	if s.Class == constant.ClassBeginner {
		return class < constant.ClassNoblesse
	}
	return class.Of(s.Class)
}

func (s *Skill) GetLevelData(level int) *SkillLevelData {
	if s.LevelData == nil {
		return nil
	}
	if level <= 0 {
		level = 1
	}
	if level > s.MaxLevel {
		level = s.MaxLevel
	}
	if data, exists := s.LevelData[level]; exists {
		return data
	}
	maxFound := 0
	for l := range s.LevelData {
		if l <= level && l > maxFound {
			maxFound = l
		}
	}
	if maxFound > 0 {
		return s.LevelData[maxFound]
	}
	return nil
}
