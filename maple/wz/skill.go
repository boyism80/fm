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

// Hits is how many times an attack of this level strikes each mob: its attack count times the stars or shots of
// each, at least one of each (UserLocal_TryShootAttack 0x7AADCA).
func (ld *SkillLevelData) Hits() int {
	return max(ld.AttackCount, 1) * max(ld.BulletCount, 1)
}

// ComboPercent is the damage percent orbs give an attack by this level of Combo Attack, or of Advanced Combo once
// Combo Attack is at its cap, with Combo Attack at level: a finisher (Panic, Coma) spends them and takes more from
// each.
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

// StatBuffs is every stat a lasting buff of this level gives: each nonzero attack, defense, accuracy, avoid, speed,
// and jump, a negative one included, as the original server put them on every lasting skill.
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
	ID           uint32
	Class        constant.ClassType
	MaxLevel     int
	MasterLevel  int
	Invisible    bool
	TimeLimited  bool
	CombatOrders bool
	Charge       bool
	// Prepare is the action the character plays while it holds a keydown skill (prepare/action).
	Prepare    string
	PartyArea  bool
	Projectile bool
	Passive    bool
	Melee      bool
	// Meso marks Meso Explosion: the client hits only the mobs near the mesos on the ground in its area, each meso by
	// 50·x·R(0.5, 1) scaled by its amount, not by the skill's damage (UserLocal_TryMesoExplosion 0x7BE243, 0x65771D).
	Meso           bool
	Actions        []string
	Weapon         int
	ElemAttr       string
	MobSkill       bool
	LevelData      map[int]*SkillLevelData
	RequiredSkills map[uint32]int
	// FinalAttacks are the Final Attack skills that may follow this attack, each with the weapon types it takes.
	FinalAttacks map[uint32][]int
	// FinalAttack is set on a skill another skill's FinalAttacks names: the client attacks with it on its own after
	// that skill (UserLocal_FireFinalAttack 0x7BF751).
	FinalAttack bool
	// FinalActions marks skillType 3: the client plays the skill with the weapon's final actions (swingOF, stabTF,
	// shootF, ...) instead of its basic ones and checks another's against them (Weapon_PickSwingAction 0x63A97F,
	// Action_InSwingTable 0x63ACBC).
	FinalActions   bool
	SummonMobCount int
	// SummonLT and SummonRB are the area a summon attacks in around itself, facing left (summon/attack1/info/range).
	SummonLT, SummonRB types.Vector2[int32]
	// SummonSP and SummonRange are where a summon's reach starts and how far it goes (summon/attack1/info/range sp
	// and r).
	SummonSP    types.Vector2[int32]
	SummonRange int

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

// meleeSkills are the skills the client attacks with on its melee path whatever weapon is held (Skill_Dispatch
// 0x7BA90D → Skill_DoMeleeAttack), a bow, crossbow, claw or gun among them.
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

// SkillState is a state the client asks of the character before it swings a skill (Skill_DoMeleeAttack 0x7BC530); a
// swing out of it shows a notice and sends nothing.
type SkillState int

const (
	SkillStateAny SkillState = iota
	// SkillStateMorph is any morph (0x7BC630).
	SkillStateMorph
	// SkillStateSuperMorph is the morph Super Transform (5121003) gives (0x7BC6F2).
	SkillStateSuperMorph
	// SkillStateCombo is a combo count over 1, an orb at least (0x7BC6CC).
	SkillStateCombo
	// SkillStateFullEnergy is a full Energy Charge (0x7BC671).
	SkillStateFullEnergy
	// SkillStateCharge is a White Knight's charge on the weapon, which Charged Blow releases.
	SkillStateCharge
	// SkillStateBattleship is riding the Battleship, a vehicle of 193xxxx (UserLocal_RidesBattleship 0x793198).
	SkillStateBattleship
	// SkillStateDarkSight is hiding in Dark Sight: Assassinate strikes for nothing out of it (0x656931).
	SkillStateDarkSight
)

// State is the state the character must be in for the client to swing the skill; the client names the skills.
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

// Hideable reports whether the client lets a character in Dark Sight use the skill: Assassinate only, but for one
// who learned Vanish (Skill_Dispatch 0x7BA9D3).
func (s *Skill) Hideable() bool {
	return s.ID == 4221001
}

// Unhides reports whether the client takes the character out of Dark Sight once the skill strikes: it cancels
// Dark Sight after Assassinate (UserLocal_TryNormalAttack 0x7A86A4).
func (s *Skill) Unhides() bool {
	return s.ID == 4221001
}

// morphSkills are the skills the client lets a morphed character use (Skill_Dispatch 0x7BACB9); any other it refuses
// with a notice. The client lets any skill through the Albatross morph (13111005), which no bot class has.
var morphSkills = []uint32{
	5121004, 5111006, 15111003, 5121005, 5101006, 15101002, 5121000, 5121009, 15111005, 5121010, 5121008, 5111002,
	15101005, 5111004, 15111001, 15001004, 15101006, 15111006,
}

// Morphable reports whether the client lets a morphed character use the skill.
func (s *Skill) Morphable() bool {
	return slices.Contains(morphSkills, s.ID)
}

// ridingSkills are the skills the client lets a riding character use (Skill_Dispatch 0x7BAAE2); any other it
// refuses with a notice, and the Battleship (5221006) again gets the rider off.
var ridingSkills = []uint32{
	1004, 10001004, 5201002, 5201003, 5211001, 5211002, 5211004, 5211005, 5220002, 5221000, 5221007, 5221008, 5221010,
}

// Rideable reports whether the client lets a riding character use the skill.
func (s *Skill) Rideable() bool {
	return slices.Contains(ridingSkills, s.ID)
}

// SkillStates are the states a skill can ask of the character, past any.
var SkillStates = []SkillState{SkillStateMorph, SkillStateSuperMorph, SkillStateCombo, SkillStateFullEnergy, SkillStateCharge, SkillStateBattleship, SkillStateDarkSight}

// Lets reports whether the client lets a character in the state use the skill.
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

// GivesState reports whether the skill puts the character in a state another skill swings from: it is a buff then,
// whatever damage it adds to the swings (a charge, Combo Attack).
func (s *Skill) GivesState() bool {
	return slices.ContainsFunc(SkillStates, func(st SkillState) bool { return slices.Contains(st.Sources(), s.ID) })
}

// Breaks reports whether the state ends under the mobs' hits rather than at its time: the Battleship falls apart
// once its durability runs out, and its cooldown starts then (the server's 5221006 script, the client's 5221999
// gauge).
func (st SkillState) Breaks() bool {
	return st == SkillStateBattleship
}

// Sources are the skills that put the character in the state: Combo Attack the orbs, Transformation and Super
// Transformation the morphs, Energy Charge the energy.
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
