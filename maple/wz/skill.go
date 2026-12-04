package wz

import (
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
	ID             uint32
	Class          constant.ClassType
	MaxLevel       int
	MasterLevel    int
	Invisible      bool
	TimeLimited    bool
	CombatOrders   bool
	Charge         bool
	PartyArea      bool
	Projectile     bool
	Passive        bool
	Melee          bool
	Action         string
	Weapon         int
	ElemAttr       string
	MobSkill       bool
	LevelData      map[int]*SkillLevelData
	RequiredSkills map[uint32]int
	SummonMobCount int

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
// (0x63AAA5): by the skill's WZ weapon, any when it has none, but for knuckle and Cygnus skills it names itself.
func (s *Skill) FitsWeapon(weaponType int) bool {
	switch s.ID {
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
