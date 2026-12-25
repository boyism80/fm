package load

import (
	"fmt"
	"strconv"
	"strings"

	lua "github.com/yuin/gopher-lua"
)

type activity struct {
	nodes  []*lua.LTable
	path   string
	logged string
}

func (a *BotActor) settle(via string, reflex bool, act *Action, events []string) {
	at := a.activity.path + ":" + via
	if at == a.activity.logged {
		return
	}
	from := "-"
	if a.activity.logged != "" {
		from = a.activity.logged
	}
	a.activity.logged = at

	by := "act"
	if reflex {
		by = "reflex"
	}
	what := act.Kind
	switch {
	case act.Skill != 0:
		what += ":" + strconv.Itoa(int(act.Skill))
	case act.Item != 0:
		what += ":" + strconv.Itoa(int(act.Item))
	}
	me, _ := a.b.Position(a.wz)
	a.activityLog.write(fmt.Sprintf("%s %s %s -> %s by=%s act=%s events=%s hp=%d/%d mp=%d/%d at=%d(%d,%d)",
		a.now.Format("15:04:05.000"), a.b.Name, from, at, by, what, strings.Join(events, ","),
		a.b.HP, a.b.MaxHP, a.b.MP, a.b.MaxMP, a.b.Map, me.X, me.Y))
}
