package load

import (
	"maps"
	"slices"
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
)

type trait struct {
	area               bool
	airborne, grounded bool
	amplified          bool
	ambush             bool
	sparing            bool
	roar               bool
	hold               time.Duration
	stream             bool
	ownRange           bool
	shot               bool
	capsule            uint32
	lucky              bool
	knockBack          bool
	shove              int
	targets            []float64
	burst              bool
	charge             string
	elements           []string
	partial            bool
	blink, teleport    bool
	sweep, splash      bool
	marks              bool
	every              time.Duration
	gives              gift
	advanced           constant.SkillID
	raised             constant.SkillID
	quick              int
}

type gift int

const (
	giftNone gift = iota
	giftStats
	giftCritical
	giftPartner
	giftExp
	giftStance
	giftSpells
	giftHP
	giftMP
	giftRage
	giftFree
)

func kept(d *wz.SkillLevelData, swing float64) (uptime, cast float64) {
	if d.Cooldown > d.Time {
		return d.Time.Seconds() / d.Cooldown.Seconds(), swing / d.Cooldown.Seconds()
	}
	return max(1-swing/d.Time.Seconds(), 0), swing / d.Time.Seconds()
}

var traits = map[constant.SkillID]*trait{
	constant.SkillBambooRain:       {grounded: true},
	constant.SkillBambooRainCygnus: {grounded: true},

	constant.SkillImprovingMaxhpIncrease:       {gives: giftHP},
	constant.SkillImprovingMaxhpIncreaseCygnus: {gives: giftHP},
	constant.SkillHpIncrease:                   {gives: giftHP},
	constant.SkillHpIncreaseCygnus:             {gives: giftHP},
	constant.SkillImprovingMaxMpIncrease:       {gives: giftMP},
	constant.SkillImprovingMaxMpIncreaseCygnus: {gives: giftMP},

	constant.SkillMapleWarrior:        {gives: giftStats},
	constant.SkillMapleWarrior1221000: {gives: giftStats},
	constant.SkillMapleWarrior1321000: {gives: giftStats},
	constant.SkillMapleWarrior2121000: {gives: giftStats},
	constant.SkillMapleWarrior2221000: {gives: giftStats},
	constant.SkillMapleWarrior2321000: {gives: giftStats},
	constant.SkillMapleWarrior3121000: {gives: giftStats},
	constant.SkillMapleWarrior3221000: {gives: giftStats},
	constant.SkillMapleWarrior4121000: {gives: giftStats},
	constant.SkillMapleWarrior4221000: {gives: giftStats},
	constant.SkillMapleWarrior5121000: {gives: giftStats},
	constant.SkillMapleWarrior5221000: {gives: giftStats},
	constant.SkillStance:              {gives: giftStance},
	constant.SkillStance1221002:       {gives: giftStance},
	constant.SkillStance1321002:       {gives: giftStance},
	constant.SkillSharpEyes:           {gives: giftCritical},
	constant.SkillSharpEyes3221002:    {gives: giftCritical},
	constant.SkillShadowPartner:       {gives: giftPartner},
	constant.SkillShadowPartnerCygnus: {gives: giftPartner},
	constant.SkillHolySymbol:          {gives: giftExp},
	constant.SkillBerserk:             {gives: giftRage},
	constant.SkillInfinity:            {gives: giftFree},
	constant.SkillInfinity2221004:     {gives: giftFree},
	constant.SkillInfinity2321004:     {gives: giftFree},

	constant.SkillComboAttack:       {advanced: constant.SkillAdvancedCombo},
	constant.SkillComboAttackCygnus: {advanced: constant.SkillAdvancedComboCygnus},
	constant.SkillRush:              {grounded: true, shove: shoveRush},
	constant.SkillRush1221007:       {grounded: true, shove: shoveRush},
	constant.SkillRush1321003:       {grounded: true, shove: shoveRush},
	constant.SkillDragonRoar:        {grounded: true, roar: true},
	constant.SkillSanctuary:         {sparing: true},
	constant.SkillChargedBlow:       {raised: constant.SkillAdvancedCharge},
	constant.SkillSoulBlade:         {ownRange: true},

	constant.SkillFireChargeSword:    {charge: "f"},
	constant.SkillFireChargeBw:       {charge: "f"},
	constant.SkillIceChargeSword:     {charge: "i"},
	constant.SkillBlizzardChargeBw:   {charge: "i"},
	constant.SkillThunderChargeSword: {charge: "l"},
	constant.SkillLightningChargeBw:  {charge: "l"},
	constant.SkillLightningCharge:    {charge: "l"},
	constant.SkillHolyChargeSword:    {charge: "h"},
	constant.SkillDivineChargeMace:   {charge: "h"},
	constant.SkillRadiantCharge:      {charge: "h"},

	constant.SkillElementAmplification:        {gives: giftSpells},
	constant.SkillElementAmplification2210001: {gives: giftSpells},
	constant.SkillElementAmplificationCygnus:  {gives: giftSpells},
	constant.SkillTeleport:                    {blink: true, teleport: true},
	constant.SkillTeleport2201002:             {blink: true, teleport: true},
	constant.SkillTeleport2301001:             {blink: true, teleport: true},
	constant.SkillEnergyBolt:                  {amplified: true},
	constant.SkillMagicClaw:                   {amplified: true},
	constant.SkillFireArrow:                   {amplified: true},
	constant.SkillPoisonBrace:                 {amplified: true},
	constant.SkillExplosion:                   {amplified: true, area: true, airborne: true},
	constant.SkillPoisonMist:                  {amplified: true},
	constant.SkillElementComposition:          {amplified: true, elements: []string{"f", "s"}},
	constant.SkillBigBang:                     {amplified: true, area: true, hold: 2 * time.Second},
	constant.SkillFireDemon:                   {amplified: true, area: true},
	constant.SkillParalyze:                    {amplified: true},
	constant.SkillMeteo:                       {amplified: true, area: true},
	constant.SkillColdBeam:                    {amplified: true},
	constant.SkillThunderbolt:                 {amplified: true, area: true},
	constant.SkillIceStrike:                   {amplified: true, area: true},
	constant.SkillThunderSpear:                {amplified: true},
	constant.SkillElementComposition2211006:   {amplified: true, elements: []string{"i", "l"}},
	constant.SkillBigBang2221001:              {amplified: true, area: true, hold: 2 * time.Second},
	constant.SkillIceDemon:                    {amplified: true, area: true},
	constant.SkillChainLightning:              {amplified: true, targets: []float64{1, .5, .25, .125, .0625, .03125}},
	constant.SkillBlizzard:                    {amplified: true, area: true},
	constant.SkillHeal:                        {area: true, airborne: true},
	constant.SkillShiningRay:                  {area: true},
	constant.SkillBigBang2321001:              {area: true, hold: 2 * time.Second},
	constant.SkillGenesis:                     {area: true},
	constant.SkillMagicClawCygnus:             {amplified: true},
	constant.SkillFireArrowCygnus:             {amplified: true},
	constant.SkillFirePillar:                  {amplified: true, area: true},
	constant.SkillMeteoCygnus:                 {amplified: true, area: true},
	constant.SkillFlameGear:                   {amplified: true},
	constant.SkillFireStrike:                  {amplified: true, area: true},

	constant.SkillPowerKnockBack:        {knockBack: true},
	constant.SkillPowerKnockBack3201003: {knockBack: true},
	constant.SkillArrowBombBow:          {burst: true},
	constant.SkillInferno:               {partial: true},
	constant.SkillBlizzard3211003:       {partial: true},
	constant.SkillIronArrowCrossbow: {targets: []float64{1, .9, .81, .729, .6561, .59049, .531441, .478296, .430467, .38741,
		.348678, .31381, .282429, .254186, .228767}},
	constant.SkillDragonPulse:        {ownRange: true},
	constant.SkillDragonPulse3221003: {ownRange: true},
	constant.SkillPiercing:           {hold: 2 * time.Second, targets: []float64{1, 1.2, 1.44, 1.728, 2.0736, 2.48832}},
	constant.SkillStormArrow:         {hold: 2 * time.Second, stream: true},
	constant.SkillStormArrowCygnus:   {hold: 2 * time.Second, stream: true},

	constant.SkillDoubleStab:          {quick: 2},
	constant.SkillLuckySeven:          {lucky: true},
	constant.SkillTripleThrow:         {lucky: true},
	constant.SkillLuckySevenCygnus:    {lucky: true},
	constant.SkillTripleThrowCygnus:   {lucky: true},
	constant.SkillFlashJump:           {blink: true},
	constant.SkillFlashJumpCygnus:     {blink: true},
	constant.SkillNinjaStorm:          {shot: true},
	constant.SkillVampire:             {shot: true},
	constant.SkillPoisonBomb:          {shot: true, hold: time.Second},
	constant.SkillNinjaAmbush:         {area: true, ambush: true},
	constant.SkillNinjaAmbush4221004:  {area: true, ambush: true},
	constant.SkillShowdown:            {marks: true},
	constant.SkillShowdown4221003:     {marks: true},
	constant.SkillAssassinate:         {grounded: true, shot: true},
	constant.SkillBoomerangStep:       {grounded: true},
	constant.SkillBackspinBlow:        {grounded: true, shove: shoveBack},
	constant.SkillCorkscrewBlow:       {hold: time.Second, shove: shoveCork},
	constant.SkillCorkscrewBlowCygnus: {hold: time.Second, shove: shoveCork},
	constant.SkillShockwave:           {grounded: true},
	constant.SkillShockwaveCygnus:     {grounded: true},
	constant.SkillBarrage:             {ownRange: true, targets: []float64{1, .5, .25, .125, .0625, .03125}},
	constant.SkillSuperTransformation: {grounded: true},
	constant.SkillDemolition:          {grounded: true},
	constant.SkillSnatch:              {grounded: true},
	constant.SkillSnatchCygnus:        {grounded: true},
	constant.SkillSharkWave:           {ownRange: true},
	constant.SkillSpark:               {ownRange: true},

	constant.SkillDoubleShot5001003: {ownRange: true},
	constant.SkillGrenade:           {shot: true, hold: time.Second},
	constant.SkillRecoilShot:        {ownRange: true},
	constant.SkillBurstFire:         {ownRange: true},
	constant.SkillFlamethrower:      {shot: true, capsule: 2331},
	constant.SkillIceSplitter:       {shot: true, capsule: 2332},
	constant.SkillHomingBeacon:      {ownRange: true},
	constant.SkillAdvancedHoming:    {ownRange: true},
	constant.SkillAerialStrike:      {grounded: true, shot: true},
	constant.SkillRapidFire:         {ownRange: true, hold: 2 * time.Second, stream: true},
	constant.SkillBattleshipCannon:  {ownRange: true, shot: true, grounded: true},
	constant.SkillBattleshipTorpedo: {shot: true, grounded: true},
	constant.SkillHypnotize:         {ownRange: true},

	constant.SkillElquines:          {sweep: true},
	constant.SkillIfrit:             {sweep: true},
	constant.SkillBahamut:           {sweep: true},
	constant.SkillIfritCygnus:       {sweep: true},
	constant.SkillPhoenix:           {splash: true},
	constant.SkillFreezer:           {splash: true},
	constant.SkillGaviota:           {splash: true, every: 1500 * time.Millisecond},
	constant.SkillWrathOfTheOctopus: {every: 1500 * time.Millisecond},
	constant.SkillLightning:         {splash: true},
	constant.SkillSoul:              {splash: true},
	constant.SkillFlame:             {splash: true},
	constant.SkillStorm:             {splash: true},
	constant.SkillDarkness:          {splash: true},
}

var plain = &trait{}

func traitOf(skill uint32) *trait {
	if t, ok := traits[constant.SkillID(skill)]; ok {
		return t
	}
	return plain
}

var givers = func() map[gift][]uint32 {
	list := make(map[gift][]uint32)
	for _, id := range slices.Sorted(maps.Keys(traits)) {
		if g := traits[id].gives; g != giftNone {
			list[g] = append(list[g], uint32(id))
		}
	}
	return list
}()

var capsules = func() []uint32 {
	var groups []uint32
	for _, t := range traits {
		if t.capsule != 0 {
			groups = append(groups, t.capsule)
		}
	}
	return groups
}()
