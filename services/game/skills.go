package game

import (
	"log"
	"time"

	"github.com/asynkron/protoactor-go/actor"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
)

type Skills struct {
	owner           *Character
	entries         map[uint32]*SkillEntry
	macros          *SkillMacros
	homingTargetOID *uint32
}

func NewSkills(owner *Character) *Skills {
	return &Skills{
		owner:   owner,
		entries: make(map[uint32]*SkillEntry),
		macros:  NewSkillMacros(owner),
	}
}

func (sc *Skills) Bind(skillID uint32, entry *SkillEntry) {
	if entry == nil || entry.Level() < 1 && entry.masterLevel < 1 {
		return
	}
	entry.owner = sc.owner
	sc.entries[skillID] = entry
}

// MoveSP takes one level off from and gives it to to, as the SP reset scroll of that job advancement does.
func (sc *Skills) MoveSP(to, from uint32, advancement int) bool {
	resources := sc.owner.gameWorld.GetResources()
	toWz := resources.GetSkill(to)
	fromWz := resources.GetSkill(from)
	if toWz == nil || fromWz == nil || toWz.Beginner || fromWz.Beginner {
		return false
	}
	if constant.ClassType(from/10000).Advancement() != advancement || constant.ClassType(to/10000).Advancement() != advancement {
		return false
	}
	source := sc.Learned(from)
	if source == nil || source.Level() == 0 {
		return false
	}
	if toWz.RequiredSkills[from] > source.Level()-1 {
		return false
	}
	for _, entry := range sc.entries {
		if entry.Level() > 0 && entry.wz.RequiredSkills[from] > source.Level()-1 {
			return false
		}
	}
	target := sc.raisable(toWz)
	if target == nil {
		return false
	}

	source.SetLevel(source.Level() - 1)
	sc.raise(target)
	return true
}

// raisable is the entry that can take one more level of skill, nil when it cannot; both SP and the SP reset scroll ask
// it.
func (sc *Skills) raisable(skill *wz.Skill) *SkillEntry {
	if !skill.Distributable || !skill.LearnableBy(sc.owner.class) || !sc.passesRequirements(skill) {
		return nil
	}
	entry := sc.Learned(skill.ID)
	if entry == nil {
		entry = NewSkillEntry(sc.owner, skill, 0, skill.DefaultMasterLevel())
	}
	// A hidden skill below the fourth class with fewer than ten levels is given by quests, not learned with SP.
	if skill.Invisible && entry.Level() == 0 && !skill.Beginner && !skill.FourthClass && skill.MaxLevel < 10 {
		return nil
	}
	if entry.Level() >= min(entry.masterLevel, skill.MaxLevel) {
		return nil
	}
	return entry
}

// raise gives entry one more level; a new entry joins the list.
func (sc *Skills) raise(entry *SkillEntry) {
	entry.SetLevel(entry.Level() + 1)
	sc.Bind(entry.wz.ID, entry)
}

// spent is the sum of the levels of the skills of a job advancement.
func (sc *Skills) spent(advancement int) int {
	sum := 0
	for _, entry := range sc.entries {
		if entry.wz.Class.Advancement() == advancement {
			sum += entry.Level()
		}
	}
	return sum
}

func (sc *Skills) passesRequirements(skill *wz.Skill) bool {
	for reqID, reqLevel := range skill.RequiredSkills {
		if entry := sc.Learned(reqID); entry == nil || entry.Level() < reqLevel {
			return false
		}
	}
	return true
}

func (sc *Skills) Register(skillID uint32, entry *SkillEntry) {
	if entry == nil || entry.Level() < 1 && entry.masterLevel < 1 {
		return
	}
	sc.Bind(skillID, entry)
	if entry.Level() > 0 {
		sc.CallHook(nil, entry, "on_passive")
	}
	sc.owner.listener.OnUpdateSkill(sc.owner, skillID, int32(entry.Level()), int32(entry.masterLevel))
}

func (sc *Skills) RestorePassives() {
	for _, entry := range sc.entries {
		if entry.Level() > 0 {
			sc.CallHook(nil, entry, "on_passive")
		}
	}
}

func (sc *Skills) Remove(skillID uint32) bool {
	entry := sc.entries[skillID]
	if entry == nil {
		return false
	}
	if entry.Level() > 0 {
		sc.CallHook(nil, entry, "on_unpassive")
	}
	delete(sc.entries, skillID)
	return true
}

func (sc *Skills) Get(skillID uint32) *SkillEntry {
	if entry := sc.entries[skillID]; entry != nil && entry.Level() > 0 && !entry.wz.Dojo {
		return entry
	}
	return sc.dojoSkill(skillID)
}

func (sc *Skills) Learned(skillID uint32) *SkillEntry {
	return sc.entries[skillID]
}

func (sc *Skills) dojoSkill(skillID uint32) *SkillEntry {
	if sc.owner.gameWorld == nil {
		return nil
	}
	w := sc.owner.gameWorld.GetResources().GetSkill(skillID)
	if w == nil || !w.Dojo {
		return nil
	}
	if sc.owner.dojo.energy < DojoEnergyFull || !sc.owner.dojo.onField() {
		return nil
	}
	return NewSkillEntry(sc.owner, w, 1, 1)
}

func (sc *Skills) ForEach(fn func(skillID uint32, entry *SkillEntry)) {
	for id, e := range sc.entries {
		fn(id, e)
	}
}

func (sc *Skills) Level(skillID uint32) int {
	entry := sc.Get(skillID)
	if entry == nil {
		return 0
	}
	return entry.Level()
}

// on_activated, which pays the HP/MP, is left to Character.Attack, which runs it after the hits land.
func (sc *Skills) UseAttack(actx actor.Context, entry *SkillEntry) bool {
	if entry == nil || entry.Level() <= 0 {
		log.Printf("Character does not have skill or skill level is 0")
		return false
	}
	if !entry.wz.Attack {
		return false
	}
	return sc.use(actx, entry, nil)
}

func (sc *Skills) LevelData(id constant.SkillID) *wz.SkillLevelData {
	entry := sc.Get(uint32(id))
	if entry == nil || entry.Level() <= 0 {
		return nil
	}
	return entry.wz.GetLevelData(entry.Level())
}

func (sc *Skills) masteries(weapon constant.WeaponType) []constant.SkillID {
	switch weapon {
	case constant.WeaponTypeSword1H, constant.WeaponTypeSword2H:
		return []constant.SkillID{constant.SkillSwordMastery, constant.SkillSwordMastery1200000, constant.SkillSwordMasteryCygnus}
	case constant.WeaponTypeAxe1H, constant.WeaponTypeAxe2H:
		return []constant.SkillID{constant.SkillAxeMastery}
	case constant.WeaponTypeBlunt1H, constant.WeaponTypeBlunt2H:
		return []constant.SkillID{constant.SkillBwMastery}
	case constant.WeaponTypeDagger:
		return []constant.SkillID{constant.SkillDaggerMastery}
	case constant.WeaponTypeSpear:
		return []constant.SkillID{constant.SkillSpearMastery}
	case constant.WeaponTypePoleArm:
		return []constant.SkillID{constant.SkillPoleArmMastery}
	case constant.WeaponTypeBow:
		if sc.owner.class >= constant.ClassNoblesse {
			return []constant.SkillID{constant.SkillBowMasteryCygnus, constant.SkillBowExpertCygnus}
		}
		return []constant.SkillID{constant.SkillBowMastery, constant.SkillBowExpert}
	case constant.WeaponTypeCrossbow:
		return []constant.SkillID{constant.SkillCrossbowMastery, constant.SkillCrossbowExpert}
	case constant.WeaponTypeClaw:
		if sc.owner.class >= constant.ClassNoblesse {
			return []constant.SkillID{constant.SkillClawMasteryCygnus}
		}
		return []constant.SkillID{constant.SkillClawMastery}
	case constant.WeaponTypeKnuckle:
		if sc.owner.class >= constant.ClassNoblesse {
			return []constant.SkillID{constant.SkillKnuckleMasteryCygnus}
		}
		return []constant.SkillID{constant.SkillKnuckleMastery}
	case constant.WeaponTypeGun:
		return []constant.SkillID{constant.SkillGunMastery}
	}
	return nil
}

// mastery is the mastery the passives of the weapon give, with what Beholder adds to a spear's or polearm's.
func (sc *Skills) mastery(weapon constant.WeaponType) int {
	mastery := 0
	for _, id := range sc.masteries(weapon) {
		if p := sc.LevelData(id); p != nil {
			mastery = max(mastery, int(p.Mastery))
		}
	}
	if weapon == constant.WeaponTypeSpear || weapon == constant.WeaponTypePoleArm {
		if p := sc.LevelData(constant.SkillBeholder); p != nil {
			mastery += int(p.Mastery)
		}
	}
	return mastery
}

func (sc *Skills) criticalLevelData(weapon constant.WeaponType) *wz.SkillLevelData {
	switch weapon {
	case constant.WeaponTypeBow, constant.WeaponTypeCrossbow:
		if sc.owner.class >= constant.ClassNoblesse {
			return sc.LevelData(constant.SkillCriticalShotCygnus)
		}
		return sc.LevelData(constant.SkillCriticalShot)
	case constant.WeaponTypeClaw:
		if sc.owner.class >= constant.ClassNoblesse {
			return sc.LevelData(constant.SkillCriticalThrowCygnus)
		}
		return sc.LevelData(constant.SkillCriticalThrow)
	case constant.WeaponTypeKnuckle:
		return sc.LevelData(constant.SkillCriticalPunch)
	}
	return nil
}

func (sc *Skills) makerLevel() int {
	skillID := uint32(constant.SkillMaker)
	if sc.owner.class.Of(constant.ClassNoblesse) {
		skillID = uint32(constant.SkillMakerCygnus)
	}
	entry := sc.Get(skillID)
	if entry == nil {
		return 0
	}
	return entry.Level()
}

func (sc *Skills) grant(skill ExchangeSkill) {
	if skill.SkillID == 0 {
		return
	}
	if sc.owner.gameWorld == nil {
		return
	}
	resources := sc.owner.gameWorld.GetResources()
	if resources == nil {
		return
	}
	wzSkill := resources.GetSkill(skill.SkillID)
	if wzSkill == nil {
		return
	}
	targetLevel := exchangeSkillTargetLevel(0, skill.Level)
	targetMaster := skill.MasterLevel
	if targetMaster <= 0 {
		targetMaster = wzSkill.DefaultMasterLevel()
	}
	entry := sc.Learned(skill.SkillID)
	if entry == nil {
		entry = NewSkillEntry(sc.owner, wzSkill, targetLevel, targetMaster)
		entry.expiration = time.Time{}
		sc.Register(skill.SkillID, entry)
	} else {
		targetLevel = exchangeSkillTargetLevel(entry.Level(), skill.Level)
		targetMaster = max(entry.masterLevel, targetMaster)
		if targetLevel != entry.Level() || targetMaster != entry.masterLevel {
			entry.SetLevels(targetLevel, targetMaster)
		}
	}
}
