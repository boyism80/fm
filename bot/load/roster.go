package load

import (
	"bytes"
	"encoding/json"
	"log"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/boyism80/fm/bot/cluster"
)

const rosterInterval = 2 * time.Second

// roster is the bots of a run as the dashboard lists them. Each bot writes its own row from its actor, at most once a
// rosterInterval; the runner sends them all to the master.
type roster struct {
	mu   sync.Mutex
	bots map[string]cluster.OnlineBot

	url    string
	client http.Client
	token  string
	// sending keeps one send at a time, as a slow master would let the next start before the last ends.
	sending sync.Mutex
	failed  bool
}

func newRoster(master, token string) *roster {
	return &roster{
		bots:   make(map[string]cluster.OnlineBot),
		url:    strings.Replace(strings.Replace(master, "ws://", "http://", 1), "wss://", "https://", 1) + "/api/load",
		client: http.Client{Timeout: rosterInterval},
		token:  token,
	}
}

func (r *roster) set(row cluster.OnlineBot) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.bots[row.Name] = row
}

// claim notes at once the ground the named bot on channel chose, so the next bot to choose sees it.
func (r *roster) claim(name string, channel int, ground uint32) {
	r.mu.Lock()
	defer r.mu.Unlock()
	row := r.bots[name]
	row.Name, row.Channel, row.Ground = name, channel, ground
	r.bots[name] = row
}

// crowd is how many bots of the run other than those named chose the ground on channel: each channel keeps its own
// mobs of a map.
func (r *roster) crowd(ground uint32, channel int, names map[string]bool) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, row := range r.bots {
		if row.Ground == ground && row.Channel == channel && !names[row.Name] {
			n++
		}
	}
	return n
}

func (r *roster) remove(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.bots, name)
}

// send tells the master the bots online now. It blocks on the network, so the runner calls it off its actor; a
// master that is not up only costs one line in the log until it comes back.
func (r *roster) send(run string) {
	r.sending.Lock()
	defer r.sending.Unlock()

	r.mu.Lock()
	report := cluster.LoadReport{Run: run, Bots: make([]cluster.OnlineBot, 0, len(r.bots))}
	for _, row := range r.bots {
		report.Bots = append(report.Bots, row)
	}
	r.mu.Unlock()
	slices.SortFunc(report.Bots, func(a, b cluster.OnlineBot) int { return strings.Compare(a.Name, b.Name) })
	r.post(report)
}

// end tells the master the run has no bots online any more.
func (r *roster) end(run string) {
	r.sending.Lock()
	defer r.sending.Unlock()
	r.post(cluster.LoadReport{Run: run, Bots: []cluster.OnlineBot{}})
}

func (r *roster) post(report cluster.LoadReport) {
	body, _ := json.Marshal(report)
	req, err := http.NewRequest(http.MethodPost, r.url, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(cluster.TokenHeader, r.token)
	res, err := r.client.Do(req)
	if err == nil {
		res.Body.Close()
		if res.StatusCode != http.StatusNoContent {
			err = &http.ProtocolError{ErrorString: res.Status}
		}
	}
	if (err != nil) != r.failed {
		r.failed = err != nil
		if r.failed {
			log.Printf("load: dashboard %s: %v", r.url, err)
		} else {
			log.Printf("load: dashboard %s reached", r.url)
		}
	}
}

// claim takes ground as the map the bot hunts on, at the exp a second with nothing priced (pace) and the meso of
// potions a second its forecast of the ground promised: the roster shows it to the other bots, the bot keeps above the hardest blow of its mobs from then
// on (danger), and its hunting there is held against that promise (ledger.promises). Only the forecast it chose the
// ground by promises: every forecast promising, one of the ways to stock up the bot weighed came to nothing, promised
// a Dark Knight 150 nothing, and its exp on the ground came to 31 times its forecast (docs/bot-history.ko.md
// 2026-12-21).
func (a *BotActor) claim(ground uint32, pace, potions float64) {
	a.ground, a.potions = ground, potions
	a.ledger.promises(ground, promise{exp: pace * a.brain.world.rates.Exp, potions: potions})
	a.roster.claim(a.b.Name, a.b.Channel(), ground)
	a.strikers = nil
	if g, ok := a.brain.world.groundOn(ground); ok {
		a.strikers = slices.Sorted(maps.Keys(g.mobs))
	}
}

// list writes the bot's row in the run's roster.
func (a *BotActor) list() {
	if a.now.Sub(a.listed) < rosterInterval {
		return
	}
	a.listed = a.now
	pos, _ := a.b.Position(a.wz)
	name, _ := a.wz.GetMapName(a.b.Map)
	a.roster.set(cluster.OnlineBot{
		Name:     a.b.Name,
		Level:    a.b.Level,
		Class:    a.b.Class,
		Map:      a.b.Map,
		MapName:  name,
		X:        pos.X,
		Y:        pos.Y,
		HP:       a.b.HP,
		MaxHP:    a.b.MaxHP,
		Activity: a.activity.path,
		Channel:  a.b.Channel(),
		Ground:   a.ground,
	})
}
