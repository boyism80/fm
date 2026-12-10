package load

// jobLine is what the game and its client give the characters of one line of jobs: how they grow, what they fight with
// and how their stats count. Nothing else asks what class a character is: what it does follows from its line, what it
// holds and what it learned.
type jobLine struct {
	// weapons are the weapon types the line fights with, whichever the kit finds better.
	weapons []int
	// wears is the line's bit in the class an equipment asks for (reqJob); 0 wears only what asks for none.
	wears int
	// first is the level of the first advancement.
	first int
	// main and second are the stats the line puts its ability points on, and calls the two its summons strike by (the
	// server's attack.summon).
	main, second string
	calls        [2]string
	// hp and mp are how far HP and MP grow a level on average (class_lib level_up).
	hp, mp int
	// accDex and accLuk are what a point of DEX and of LUK adds to accuracy, and dodge what DEX and LUK give of avoid
	// (0x64ADD0).
	accDex, accLuk float64
	dodge          func(dex, luk int) int
	// least and most bound the chance in percent that a mob's physical hit misses (CalcMobPhysicalMiss 0x657F84).
	least, most float64
	// standard is the line's row of the standard weapon defense (Base.wz/StandardPDD), and guard what the stats add to
	// the weapon defense against a physical hit (CalcMobPhysicalDamage 0x6587B5).
	standard int
	guard    func(s charStats) float64
	// ward is the share of the magic defense and of the stats with it that comes off a spell (CalcMobMagicDamage
	// 0x658B98).
	ward float64
}

func lightGuard(s charStats) float64 {
	return float64(s.luk)*0.25 + float64(s.dex)/3.5 + float64(s.str)*0.4 + float64(s.intl)/9
}

func heavyGuard(s charStats) float64 {
	return float64(s.luk+s.dex)*0.25 + float64(s.intl)/9 + float64(s.str)/3.5
}

func plainDodge(dex, luk int) int { return dex/4 + luk/2 }

// jobLines are the lines by the first digits of the job: 11 is fighters (110 to 112), 1 the warriors that have no line
// of their own. A Cygnus job has its line where the client names the explorers' job only (151).
var jobLines = func() map[int]*jobLine {
	beginner := &jobLine{weapons: []int{30}, first: 10, main: "힘", second: "덱스", calls: [2]string{"덱스", "힘"}, hp: 14, mp: 11,
		accDex: 0.8, accLuk: 0.5, dodge: plainDodge, least: 2, most: 80, guard: lightGuard, ward: 0.25}
	with := func(base *jobLine, change func(l *jobLine)) *jobLine {
		line := *base
		change(&line)
		return &line
	}
	armed := func(base *jobLine, weapon int) *jobLine {
		return with(base, func(l *jobLine) { l.weapons = []int{weapon} })
	}

	warrior := with(beginner, func(l *jobLine) {
		l.wears, l.standard, l.guard = 1<<0, 1, heavyGuard
		l.calls, l.hp, l.mp = [2]string{"힘", "덱스"}, 26, 5
	})
	magician := with(beginner, func(l *jobLine) {
		l.wears, l.standard, l.ward = 1<<1, 2, 0.3
		l.weapons, l.first, l.main, l.second, l.hp, l.mp = []int{37, 38}, 8, "인트", "럭", 12, 23
	})
	marksman := with(beginner, func(l *jobLine) {
		l.wears, l.standard = 1<<2, 3
		l.weapons, l.main, l.second, l.hp, l.mp = []int{45}, "덱스", "힘", 22, 15
		l.accDex, l.accLuk = 0.6, 0.3
	})
	thief := with(marksman, func(l *jobLine) {
		l.wears, l.standard, l.least, l.most = 1<<3, 4, 5, 95
		l.weapons, l.main, l.second, l.calls = []int{47}, "럭", "덱스", [2]string{"럭", "덱스"}
	})
	pirate := with(marksman, func(l *jobLine) {
		l.wears, l.standard, l.mp = 1<<4, 5, 20
		l.weapons, l.main, l.second, l.calls = []int{48}, "힘", "덱스", [2]string{"힘", "덱스"}
	})
	brawler := with(pirate, func(l *jobLine) { l.hp = 39 })
	return map[int]*jobLine{
		0: beginner,
		1: armed(warrior, 40), 10: warrior, 13: armed(warrior, 43), 210: armed(warrior, 44), 211: armed(warrior, 44),
		2: magician,
		3: marksman, 32: armed(marksman, 46),
		4: thief, 42: armed(thief, 33),
		5: pirate, 151: brawler,
		51: with(brawler, func(l *jobLine) {
			l.accDex = 0.9
			l.dodge = func(dex, luk int) int { return int(1.5*float64(dex) + float64(luk/2)) }
		}),
		52: with(pirate, func(l *jobLine) {
			l.weapons, l.main, l.second = []int{49}, "덱스", "힘"
			l.dodge = func(dex, luk int) int { return luk/2 + dex/8 }
		}),
	}
}()

// lineOf is the line of the class: its own, else the explorers' of the same job, else that of its first job.
func lineOf(class int) *jobLine {
	for _, key := range []int{class / 10, class % 1000 / 10} {
		if l, ok := jobLines[key]; ok && key >= 10 {
			return l
		}
	}
	return jobLines[class%1000/100]
}

// stat is the stat of the name, worn gear counted.
func (s charStats) stat(name string) int {
	switch name {
	case "힘":
		return s.str
	case "덱스":
		return s.dex
	case "인트":
		return s.intl
	}
	return s.luk
}
