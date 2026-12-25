package load

import (
	"github.com/boyism80/fm/maple/constant"
)

type weaponKind struct {
	masteries        []uint32
	expert, boost    uint32
	criticals        []uint32
	reach            int
	longer           []uint32
	ammo, ammoOf     uint32
	recharges        bool
	plain            uint32
	floored          bool
	casts            bool
	free             bool
	hit, swung       formula
	apt, moves       map[string]formula
	swinging, roared *formula
}

type formula struct {
	main   string
	part   float64
	others []string
	over   float64
}

func (f formula) figure(s charStats, w float64, main func(stat int) float64) float64 {
	rest := 0
	for _, name := range f.others {
		rest += s.stat(name)
	}
	return (f.part*main(s.stat(f.main)) + float64(rest)) * w / f.over
}

func strong(part float64) formula {
	return formula{main: "힘", part: part, others: []string{"덱스"}, over: 100}
}

func aimed(part, over float64) formula {
	return formula{main: "덱스", part: part, others: []string{"힘"}, over: over}
}

func sly(part, over float64) formula {
	return formula{main: "럭", part: part, others: []string{"힘", "덱스"}, over: over}
}

var weaponKinds = func() map[int]*weaponKind {
	bow := weaponKind{masteries: []uint32{3100000}, expert: 3120005, criticals: []uint32{3000001, 13000000},
		reach: 300, longer: []uint32{3000002, 13000001}, ammo: 2060, ammoOf: 1000, plain: 2060000, floored: true, free: true,
		hit: aimed(3.4, 100), swung: aimed(1, 200)}
	crossbow := bow
	crossbow.masteries, crossbow.expert, crossbow.ammo, crossbow.plain = []uint32{3200000}, 3220004, 2061, 2061000
	crossbow.hit = aimed(3.6, 100)
	swingOneHanded, swingTwoHanded, swingSpear, swingPolearm, roar := strong(4.4), strong(4.8), strong(3), strong(5), strong(4)
	return map[int]*weaponKind{
		30: {masteries: []uint32{1100000, 1200000}, hit: strong(4)},
		31: {masteries: []uint32{1100001}, hit: strong(3.2), swinging: &swingOneHanded},
		32: {masteries: []uint32{1200001}, hit: strong(3.2), swinging: &swingOneHanded},
		33: {masteries: []uint32{4200000}, hit: strong(4), apt: map[string]formula{"럭": sly(3.6, 100)}},
		37: {casts: true, hit: strong(3.2), swinging: &swingOneHanded},
		38: {casts: true, hit: strong(3.2), swinging: &swingOneHanded},
		40: {masteries: []uint32{1100000, 1200000}, hit: strong(4.6)},
		41: {masteries: []uint32{1100001}, hit: strong(3.4), swinging: &swingTwoHanded},
		42: {masteries: []uint32{1200001}, hit: strong(3.4), swinging: &swingTwoHanded},
		43: {masteries: []uint32{1300000}, boost: uint32(constant.SkillBeholder), hit: strong(5), swinging: &swingSpear, roared: &roar},
		44: {masteries: []uint32{1300001}, boost: uint32(constant.SkillBeholder), hit: strong(3), swinging: &swingPolearm, roared: &roar},
		45: &bow,
		46: &crossbow,
		47: {masteries: []uint32{4100000}, criticals: []uint32{4100001, 14100001}, reach: 200, longer: []uint32{4000001, 14000001},
			ammo: 207, ammoOf: 10000, plain: 2070000, recharges: true, hit: sly(3.6, 100), swung: sly(1, 150)},
		48: {masteries: []uint32{5100001}, criticals: []uint32{15110000}, hit: strong(4.8)},
		49: {masteries: []uint32{5200000}, reach: 200, ammo: 233, ammoOf: 10000, plain: 2330000, recharges: true,
			hit: aimed(3.6, 100), swung: aimed(1, 200), moves: map[string]formula{"somersault": aimed(1.8, 100), "straight": aimed(1.8, 100)}},
	}
}()

func (k *weaponKind) shoots() bool { return k.ammo != 0 }

func (k *weaponKind) fires(itemID uint32) bool {
	return k.ammo != 0 && itemID/k.ammoOf == k.ammo
}

var bare = &weaponKind{hit: formula{main: "힘", part: 4.2, over: 100}}

func weaponOf(typ int) *weaponKind {
	if k, ok := weaponKinds[typ]; ok {
		return k
	}
	return bare
}

func projectileFor(weaponType int, itemID uint32) bool {
	return weaponOf(weaponType).fires(itemID)
}
