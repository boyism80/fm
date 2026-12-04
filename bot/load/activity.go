package load

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	lua "github.com/yuin/gopher-lua"
)

// activity is where the bot settled in the brain's activity tree: the nodes from the root down to the leaf, and the
// branch that chose the last action, the leaf's or a reflex's.
type activity struct {
	nodes []*lua.LTable
	path  string
	via   string
}

// settle moves the bot to the nodes the tree led to and records the change when the nodes or the branch differ from
// the last decision.
func (a *BotActor) settle(nodes []*lua.LTable, names []string, via string, reflex bool, act *Action, events []string) {
	path := strings.Join(names, "/")
	if path == a.activity.path && via == a.activity.via {
		a.activity.nodes = nodes
		return
	}
	from := "-"
	if a.activity.path != "" {
		from = a.activity.path + ":" + a.activity.via
	}
	a.activity = activity{nodes: nodes, path: path, via: via}

	kind := ""
	if act != nil {
		kind = act.Kind
	}
	by := "act"
	if reflex {
		by = "reflex"
	}
	me, _ := a.b.Position(a.wz)
	a.activityLog.write(fmt.Sprintf("%s %s %s -> %s:%s by=%s act=%s events=%s hp=%d/%d mp=%d/%d at=%d(%d,%d)",
		a.now.Format("15:04:05.000"), a.b.Name, from, path, via, by, kind, strings.Join(events, ","),
		a.b.HP, a.b.MaxHP, a.b.MP, a.b.MaxMP, a.b.Map, me.X, me.Y))
}

// activityLog is the run's record of every bot's activity changes, one line each, which all bots write to.
type activityLog struct {
	mu   sync.Mutex
	file *os.File
}

func newActivityLog(dir, runID string) (*activityLog, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	file, err := os.Create(filepath.Join(dir, runID+"-activity.log"))
	if err != nil {
		return nil, err
	}
	return &activityLog{file: file}, nil
}

func (l *activityLog) write(line string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	fmt.Fprintln(l.file, line)
}

func (l *activityLog) close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.file.Close()
}
