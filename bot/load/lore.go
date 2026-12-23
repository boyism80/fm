package load

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"sync"

	"github.com/boyism80/fm/maple/constant"
)

// lore is what bots of each class found hunting each ground before this run: how much of their forecasts it earned,
// less what their deaths there took, how much of the potions they told of it drank, and in how many seconds (hunted). A
// player knows a ground from those who hunted it
// as well as from the forecast, and a ground the forecast praises that hunts poorly for its class is known as such
// before the bot goes there. It also keeps what a point of HP and of MP cost the bots of each class and level
// (pointTimes), by which a bot not yet made puts its SP as one of its class would. It holds still for the run, so every
// bot of a run chooses by the same lore; what the bots find in it is kept by bot (record) and added on once the run
// ends (save).
type lore struct {
	mu    sync.Mutex
	path  string
	known map[constant.ClassType]map[uint32]foundHunt
	paid  map[constant.ClassType]map[int]pointTimes
	found map[string]foundLore
}

// tally is what hunting came to (found) against what its forecasts said of the same time (told), over so many seconds.
// Tallies add up by what they hold, not by their shares: a ground forecast to take next to no potions took 15 times
// that, which as a share told every other ground of its class to take 15 times its own (docs/bot-history.ko.md
// 2026-12-22).
type tally struct{ found, told, seconds float64 }

func (t tally) add(o tally) tally {
	return tally{found: t.found + o.found, told: t.told + o.told, seconds: t.seconds + o.seconds}
}

// share is how much of the forecasts came true, held to prior as if that had been found for knownSeconds.
func (t tally) share(prior float64) float64 {
	if t.told <= 0 {
		return prior
	}
	return (t.found/t.told*t.seconds + knownSeconds*prior) / (t.seconds + knownSeconds)
}

// foundHunt is what hunting a ground came to against its forecasts: the exp it earned, in the seconds the forecasts would
// have earned it in, and the meso of the potions it drank.
type foundHunt struct{ exp, potions tally }

// foundLore is what one bot found on its grounds this run, the latest of it, and what a point cost it at its level.
type foundLore struct {
	class   constant.ClassType
	level   int
	grounds map[uint32]foundHunt
	paid    *pointTimes
}

// loreFile is the lore as its file keeps it.
type loreFile struct {
	Grounds map[constant.ClassType]map[uint32]loreEntry `json:"grounds"`
	Paid    map[constant.ClassType]map[int]loreTimes    `json:"paid"`
}

type loreEntry struct {
	Earned  float64 `json:"earned"`
	Seconds float64 `json:"seconds"`
	Potions struct {
		Drank   float64 `json:"drank"`
		Told    float64 `json:"told"`
		Seconds float64 `json:"seconds"`
	} `json:"potions"`
}

type loreTimes struct {
	HP    float64 `json:"hp"`
	MP    float64 `json:"mp"`
	Spare float64 `json:"spare"`
}

// readLore reads the lore kept at path; none where path is empty or holds no file yet.
func readLore(path string) (*lore, error) {
	l := &lore{
		path: path, known: make(map[constant.ClassType]map[uint32]foundHunt), paid: make(map[constant.ClassType]map[int]pointTimes),
		found: make(map[string]foundLore),
	}
	if path == "" {
		return l, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return nil, err
	}
	var f loreFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	for class, grounds := range f.Grounds {
		l.known[class] = make(map[uint32]foundHunt, len(grounds))
		for id, t := range grounds {
			l.known[class][id] = foundHunt{
				exp:     tally{found: t.Earned, told: t.Seconds, seconds: t.Seconds},
				potions: tally{found: t.Potions.Drank, told: t.Potions.Told, seconds: t.Potions.Seconds},
			}
		}
	}
	for class, levels := range f.Paid {
		l.paid[class] = make(map[int]pointTimes, len(levels))
		for level, t := range levels {
			l.paid[class][level] = pointTimes{hp: t.HP, mp: t.MP, spare: t.Spare}
		}
	}
	return l, nil
}

// grounds is what bots of class found on each ground before this run.
func (l *lore) grounds(class constant.ClassType) map[uint32]foundHunt {
	return l.known[class]
}

// pointTimes is what a point of HP and of MP cost the bots of class before this run at the level nearest the one
// given; false where none of them hunted.
func (l *lore) pointTimes(class constant.ClassType, level int) (pointTimes, bool) {
	best, nearest := pointTimes{}, -1
	for lv, t := range l.paid[class] {
		d := max(lv-level, level-lv)
		if nearest < 0 || d < nearest || d == nearest && lv < level {
			best, nearest = t, d
		}
	}
	return best, nearest >= 0
}

// record keeps what bot found on its grounds so far this run, and what a point cost it at its level; nil where it has
// not hunted.
func (l *lore) record(bot string, class constant.ClassType, level int, grounds map[uint32]foundHunt, paid *pointTimes) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.found[bot] = foundLore{class: class, level: level, grounds: grounds, paid: paid}
}

// save writes the lore with what the bots found this run added to it to its path.
func (l *lore) save() error {
	if l.path == "" {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	f := loreFile{Grounds: make(map[constant.ClassType]map[uint32]loreEntry), Paid: make(map[constant.ClassType]map[int]loreTimes)}
	add := func(class constant.ClassType, grounds map[uint32]foundHunt) {
		if f.Grounds[class] == nil {
			f.Grounds[class] = make(map[uint32]loreEntry)
		}
		for id, t := range grounds {
			e := f.Grounds[class][id]
			e.Earned, e.Seconds = e.Earned+t.exp.found, e.Seconds+t.exp.seconds
			e.Potions.Drank += t.potions.found
			e.Potions.Told += t.potions.told
			e.Potions.Seconds += t.potions.seconds
			f.Grounds[class][id] = e
		}
	}
	for class, grounds := range l.known {
		add(class, grounds)
	}
	for _, b := range l.found {
		add(b.class, b.grounds)
	}
	// What a point costs is the economy of now: what this run's bots of a class and level paid, on average, replaces
	// what the runs before found.
	paid := func(class constant.ClassType, level int, t loreTimes) {
		if f.Paid[class] == nil {
			f.Paid[class] = make(map[int]loreTimes)
		}
		f.Paid[class][level] = t
	}
	for class, levels := range l.paid {
		for level, t := range levels {
			paid(class, level, loreTimes{HP: t.hp, MP: t.mp, Spare: t.spare})
		}
	}
	type key struct {
		class constant.ClassType
		level int
	}
	sums, counts := make(map[key]loreTimes), make(map[key]float64)
	for _, b := range l.found {
		if b.paid == nil {
			continue
		}
		k := key{b.class, b.level}
		sums[k] = loreTimes{HP: sums[k].HP + b.paid.hp, MP: sums[k].MP + b.paid.mp, Spare: sums[k].Spare + b.paid.spare}
		counts[k]++
	}
	for k, sum := range sums {
		paid(k.class, k.level, loreTimes{HP: sum.HP / counts[k], MP: sum.MP / counts[k], Spare: sum.Spare / counts[k]})
	}
	data, err := json.MarshalIndent(f, "", "\t")
	if err != nil {
		return err
	}
	return os.WriteFile(l.path, data, 0o644)
}

// hunts is what bots of each class found on each ground: how much of their forecasts they earned there, and in how
// long.
type hunts map[constant.ClassType]map[uint32]tally

// fit splits what each class earned of its forecasts on each ground into how much its forecasts miss on every ground
// (bias, the class's own play) and how much more or less each mob yields than forecast to every class (effects), so
// that a class earns its bias times the effects of a ground's mobs by the share of its exp each keeps (shares). Each
// is held to 1 for the knownSeconds of hunting it is known by, and the two are found in turn from each other: a class
// that hunted one ground only is known by the mobs other classes met there, and a mob one class met only by what that
// class earns elsewhere.
func (h hunts) fit(shares func(ground uint32) map[uint32]float64) (bias map[constant.ClassType]float64, effects map[uint32]float64) {
	bias = make(map[constant.ClassType]float64)
	effects = make(map[uint32]float64)
	for class, grounds := range h {
		bias[class] = 1
		for ground := range grounds {
			for mob := range shares(ground) {
				effects[mob] = 1
			}
		}
	}
	for range fitRounds {
		mobs := make(map[uint32]tally)
		for class, grounds := range h {
			for ground, t := range grounds {
				for mob, share := range shares(ground) {
					mobs[mob] = mobs[mob].add(tally{found: t.found / bias[class] * share, told: t.told * share, seconds: t.seconds * share})
				}
			}
		}
		for mob, f := range mobs {
			effects[mob] = f.share(1)
		}
		for class, grounds := range h {
			var c tally
			for ground, t := range grounds {
				effect := 0.0
				for mob, share := range shares(ground) {
					effect += share * effects[mob]
				}
				if effect <= 0 {
					continue
				}
				c = c.add(tally{found: t.found / effect, told: t.told, seconds: t.seconds})
			}
			bias[class] = c.share(1)
		}
	}
	return bias, effects
}

// fitRounds is how many times fit finds the biases and the effects from each other.
const fitRounds = 8
