package load

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"sync"

	"github.com/boyism80/fm/maple/constant"
)

type lore struct {
	mu    sync.Mutex
	path  string
	known map[constant.ClassType]map[uint32]foundHunt
	paid  map[constant.ClassType]map[int]pointTimes
	found map[string]foundLore
}

type tally struct{ found, told, seconds float64 }

func (t tally) add(o tally) tally {
	return tally{found: t.found + o.found, told: t.told + o.told, seconds: t.seconds + o.seconds}
}

func (t tally) share(prior float64) float64 {
	if t.told <= 0 {
		return prior
	}
	return (t.found/t.told*t.seconds + knownSeconds*prior) / (t.seconds + knownSeconds)
}

type foundHunt struct{ exp, potions tally }

type foundLore struct {
	class   constant.ClassType
	level   int
	grounds map[uint32]foundHunt
	paid    *pointTimes
}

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

func (l *lore) grounds(class constant.ClassType) map[uint32]foundHunt {
	return l.known[class]
}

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

func (l *lore) record(bot string, class constant.ClassType, level int, grounds map[uint32]foundHunt, paid *pointTimes) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.found[bot] = foundLore{class: class, level: level, grounds: grounds, paid: paid}
}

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

type hunts map[constant.ClassType]map[uint32]tally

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

const fitRounds = 8
