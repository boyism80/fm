package constant

type ClassType uint16

const (
	ClassBeginner           ClassType = 0
	ClassWarrior            ClassType = 100
	ClassFighter            ClassType = 110
	ClassCrusader           ClassType = 111
	ClassHero               ClassType = 112
	ClassPage               ClassType = 120
	ClassWhiteKnight        ClassType = 121
	ClassPaladin            ClassType = 122
	ClassSpearman           ClassType = 130
	ClassDragonKnight       ClassType = 131
	ClassDarkKnight         ClassType = 132
	ClassMagician           ClassType = 200
	ClassFpWizard           ClassType = 210
	ClassFpMage             ClassType = 211
	ClassFpArchMage         ClassType = 212
	ClassIlWizard           ClassType = 220
	ClassIlMage             ClassType = 221
	ClassIlArchMage         ClassType = 222
	ClassCleric             ClassType = 230
	ClassPriest             ClassType = 231
	ClassBishop             ClassType = 232
	ClassBowman             ClassType = 300
	ClassHunter             ClassType = 310
	ClassRanger             ClassType = 311
	ClassBowmaster          ClassType = 312
	ClassCrossbowman        ClassType = 320
	ClassSniper             ClassType = 321
	ClassCrossbowmaster     ClassType = 322
	ClassThief              ClassType = 400
	ClassAssassin           ClassType = 410
	ClassHermit             ClassType = 411
	ClassNightlord          ClassType = 412
	ClassBandit             ClassType = 420
	ClassChiefBandit        ClassType = 421
	ClassShadower           ClassType = 422
	ClassPirate             ClassType = 500
	ClassBrawler            ClassType = 510
	ClassGunslinger         ClassType = 520
	ClassMarauder           ClassType = 511
	ClassOutlaw             ClassType = 521
	ClassBuccaneer          ClassType = 512
	ClassCorsair            ClassType = 522
	ClassMapleleafBrigadier ClassType = 800
	ClassGM                 ClassType = 900
	ClassSuperGM            ClassType = 910
)

func (c ClassType) parent() (ClassType, bool) {
	switch {
	case c%10 != 0:
		return c - 1, true
	case c%100 == 0:
		return 0, false
	default:
		return c / 100 * 100, true
	}
}

func (c ClassType) Advancement() int {
	advancement := 0
	for {
		parent, ok := c.parent()
		if !ok {
			if c == ClassBeginner {
				return advancement
			}
			return advancement + 1
		}
		advancement++
		c = parent
	}
}

var AdvanceLevels = []int{30, 70, 120}

// SkillPointLimit is the most SP the client lets a character of the level put in the skills of the class together: what
// the advancement to the class and the levels since gave (the skill window's raise button, 0x726D0B). SP left from an
// earlier advancement does not go into a later one's skills. It is false for the first job, which has no limit.
func (c ClassType) SkillPointLimit(level int) (int, bool) {
	advancement := c.Advancement()
	if advancement < 2 {
		return 0, false
	}
	since := level - AdvanceLevels[advancement-2]
	if since < 0 {
		return 0, true
	}
	if advancement == 4 {
		return 3 + 3*since, true
	}
	return 1 + 3*since, true
}

func (c ClassType) Of(ancestor ClassType) bool {
	for {
		if c == ancestor {
			return true
		}
		parent, ok := c.parent()
		if !ok {
			return false
		}
		c = parent
	}
}

func AllClassConstants() map[string]ClassType {
	return map[string]ClassType{
		"Beginner":           ClassBeginner,
		"Warrior":            ClassWarrior,
		"Fighter":            ClassFighter,
		"Crusader":           ClassCrusader,
		"Hero":               ClassHero,
		"Page":               ClassPage,
		"WhiteKnight":        ClassWhiteKnight,
		"Paladin":            ClassPaladin,
		"Spearman":           ClassSpearman,
		"DragonKnight":       ClassDragonKnight,
		"DarkKnight":         ClassDarkKnight,
		"Magician":           ClassMagician,
		"FpWizard":           ClassFpWizard,
		"FpMage":             ClassFpMage,
		"FpArchMage":         ClassFpArchMage,
		"IlWizard":           ClassIlWizard,
		"IlMage":             ClassIlMage,
		"IlArchMage":         ClassIlArchMage,
		"Cleric":             ClassCleric,
		"Priest":             ClassPriest,
		"Bishop":             ClassBishop,
		"Bowman":             ClassBowman,
		"Hunter":             ClassHunter,
		"Ranger":             ClassRanger,
		"Bowmaster":          ClassBowmaster,
		"Crossbowman":        ClassCrossbowman,
		"Sniper":             ClassSniper,
		"Crossbowmaster":     ClassCrossbowmaster,
		"Thief":              ClassThief,
		"Assassin":           ClassAssassin,
		"Hermit":             ClassHermit,
		"Nightlord":          ClassNightlord,
		"Bandit":             ClassBandit,
		"ChiefBandit":        ClassChiefBandit,
		"Shadower":           ClassShadower,
		"Pirate":             ClassPirate,
		"Brawler":            ClassBrawler,
		"Gunslinger":         ClassGunslinger,
		"Marauder":           ClassMarauder,
		"Outlaw":             ClassOutlaw,
		"Buccaneer":          ClassBuccaneer,
		"Corsair":            ClassCorsair,
		"MapleleafBrigadier": ClassMapleleafBrigadier,
		"GM":                 ClassGM,
		"SuperGM":            ClassSuperGM,
	}
}
