package load

import (
	"maps"
	"slices"
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
)

// trait is what the client or the game's scripts do with a skill that its WZ data does not say. What a skill is to
// the bot comes from its data and its trait alone, whatever the class that has it.
type trait struct {
	// area is a spell the client casts on the mobs in its lt/rb box; any other spell flies as a bolt
	// (UserLocal_TryMagicAttack 0x7AC0CA).
	area bool
	// airborne is a spell the client casts in the air (UserLocal_TryMagicAttack 0x7ABDE8), and grounded a swing it makes
	// only from a floor (UserLocal_TryNormalAttack 0x7A7945).
	airborne, grounded bool
	// amplified is a spell whose MP the learned Element Amplification multiplies by its x (Skill_ElementAmplification
	// 0x63A248).
	amplified bool
	// ambush is a skill the client casts on the mobs in its box rather than swings (Skill_UseOnMobs 0x7BCE88): the server
	// puts Ninja Ambush on each, which takes (level+30)·damage·(STR+LUK)/2000 HP of it, at most 30000, every second of the
	// skill's time and never its last 1 HP (the game's combat.apply_ninja_ambush_skill, MobPoisonTickTimer).
	ambush bool
	// sparing is an attack the game's skill script cuts to leave a mob that is no boss 1 HP (script/skill/1221011.lua):
	// it never kills one, and another attack finishes it.
	sparing bool
	// roar is an attack that takes x percent of the user's max HP in place of an hpCon, refused under half of it
	// (Skill_CheckUseCost 0x638F6C), and stuns the user y seconds (the server's skill script).
	roar bool
	// hold is how long the client counts the key of the attack held at the most, for one it makes by holding it
	// (Skill_IsKeyDown 0x4CF4ED, Skill_KeyDownMaxTime 0x7A39F0). The Monster Magnets are keydown skills too, but pull mobs
	// rather than strike them, and the hunt never picks them.
	hold time.Duration
	// stream is a keydown attack that shoots again and again while the key is held and stops with it, instead of
	// striking once on release (UserLocal_Update 0x7A36C6, Skill_KeyDownRelease 0x7B1897), and whose shots the client does
	// not count in place (UserLocal_TryShootAttack).
	stream bool
	// ownRange is a shot that flies as far as the skill's own range rather than the weapon's (UserLocal_TryShootAttack
	// 0x7AA19F).
	ownRange bool
	// shot is a skill whose hit the client figures as a shot or a throw though its action is neither (0x6548E4).
	shot bool
	// capsule is the group of the bullets only this skill fires (UserLocal_FindProjectile 0x7A2103).
	capsule uint32
	// lucky is a throw whose damage comes of LUK alone (0x6548E4).
	lucky bool
	// knockBack is a swing whose prop the client adds to the weapon's knockback roll (UserLocal_TryNormalAttack 0x7A8A62).
	knockBack bool
	// shove is the push of a swing that sends mobs toward a point past its box (mobShoves).
	shove int
	// targets are what the client multiplies each hit on the i-th target of the attack by (0x632A1C: 0x970358, 0x9703D0,
	// 0x970448); a target past the table takes nothing.
	targets []float64
	// burst is an arrow that bursts on the first mob it hits: that target takes half and the rest x percent.
	burst bool
	// charge is the element the skill puts on every weapon hit as a charge on the weapon.
	charge string
	// elements are the two elements a hit of the skill takes half of each, and partial a skill that takes its element at
	// its x percent (0x656D6B).
	elements []string
	partial  bool
	// blink is a skill that moves the character at once, teleport one the client lets through while a spell plays
	// (Skill_Dispatch 0x7BC081 hands it to UserLocal_TeleportInField with no check of the action under way).
	blink, teleport bool
	// sweep is a summon that searches both sides of itself for mobs in its attack box and strikes the side with more
	// (Summon_TryAttack 0x6685B1); every other strikes the mob nearest its owner that it reaches, and a splash one the mobs
	// in its attack box around that as well (Summon_TryAttack 0x66878A).
	sweep, splash bool
	// marks is Showdown: each mob it hits and leaves alive takes, on the skill's prop, x percent more of its exp to the
	// one who kills it, and as much weapon and magic defense, for the skill's time (the game's combat.apply_showdown,
	// Mob.expFor).
	marks bool
	// every is how long a summon waits between attacks, for one that waits less than most (summonInterval).
	every time.Duration
	// gives is what the skill's script does for the character beyond its data.
	gives gift
	// advanced is the skill that raises the orbs of a Combo Attack (combo).
	advanced constant.SkillID
	// raised is the skill whose damage the client gives the attack in place of its own once the character learned it
	// (UserLocal_TryNormalAttack 0x7A889E), and whose x is the percent chance that a mob the attack strikes leaves the
	// state it swings from; without it the attack ends that state (the game's 1211002.lua).
	raised constant.SkillID
	// quick is how many degrees faster than the weapon the attack swings (Attack_SpeedDegree 0x639B2F).
	quick int
}

// gift is what a buff or a passive gives the character through its script.
type gift int

const (
	giftNone gift = iota
	// giftStats raises every stat by x percent.
	giftStats
	// giftCritical raises the critical chance and damage of every hit of the party by x and y (BuffFlag.SharpEyes).
	giftCritical
	// giftPartner repeats each hit at its y percent.
	giftPartner
	// giftExp raises the experience by x percent.
	giftExp
	// giftStance keeps hits from pushing the character at its prop.
	giftStance
	// giftSpells raises the damage of every spell to its y percent.
	giftSpells
	// giftHP and giftMP raise max HP or MP at each level up by x (the game's level-up hook, class_lib.hp_skill and
	// mp_skill).
	giftHP
	giftMP
	// giftRage raises the damage of every hit by its damage percent while HP is at most x percent of the most.
	giftRage
	// giftFree lets the character use its skills for no MP.
	giftFree
)

// kept is the share of its time a buff is up with a character that casts it again as soon as it ends and it may, and
// the share its casts take, each swing seconds.
func kept(d *wz.SkillLevelData, swing float64) (uptime, cast float64) {
	if d.Cooldown > d.Time {
		return d.Time.Seconds() / d.Cooldown.Seconds(), swing / d.Cooldown.Seconds()
	}
	return max(1-swing/d.Time.Seconds(), 0), swing / d.Time.Seconds()
}

// traits are the skills that have any.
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
	constant.SkillBattleshipCannon:  {ownRange: true, shot: true},
	constant.SkillBattleshipTorpedo: {shot: true},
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

// plain is the trait of a skill its data says all of.
var plain = &trait{}

// traitOf is the trait of the skill.
func traitOf(skill uint32) *trait {
	if t, ok := traits[constant.SkillID(skill)]; ok {
		return t
	}
	return plain
}

// givers are the skills that give each gift, in id order.
var givers = func() map[gift][]uint32 {
	list := make(map[gift][]uint32)
	for _, id := range slices.Sorted(maps.Keys(traits)) {
		if g := traits[id].gives; g != giftNone {
			list[g] = append(list[g], uint32(id))
		}
	}
	return list
}()

// capsules are the bullet groups only one skill fires.
var capsules = func() []uint32 {
	var groups []uint32
	for _, t := range traits {
		if t.capsule != 0 {
			groups = append(groups, t.capsule)
		}
	}
	return groups
}()
