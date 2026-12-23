package cluster

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// TokenEnv is the environment variable that holds the agent token, so that it does not show among the arguments.
const TokenEnv = "FM_BOT_TOKEN"

const (
	// JobSuites is to run an agent (Agent) that takes the suites of the integration runs, and JobMeasure to play the runs
	// of the measurements (-mode play).
	JobSuites  = "suites"
	JobMeasure = "measure"
)

// Work is what a worker is to run: the bot of a code, for a measurement where its job is that. The zero Work is nothing.
type Work struct {
	Code string `json:"code"`
	Run  string `json:"run,omitempty"`
}

// Worker stays connected to a master and keeps the bot of the code the master names running at its job. It knows nothing
// of what the bot does, so it need not change with it.
type Worker struct {
	job    string
	master string
	token  string
	name   string
	wz     string
	dir    string
	args   []string
	// fetched is the code laid out in dir.
	fetched string
	work    Work
	stop    context.CancelFunc
	ended   chan struct{}
	mu      sync.Mutex
	conn    *websocket.Conn
	// unfit is what the master is told of a work this machine cannot do, nil while it can. The master is told again at
	// each connection, as the one before may have broken before it heard.
	unfit *Message
}

// NewWorker makes a worker that keeps the bot it runs in dir and gives it args besides its own.
func NewWorker(job, master, token, name, wz, dir string, args []string) (*Worker, error) {
	if job != JobSuites && job != JobMeasure {
		return nil, fmt.Errorf("unknown job %q (want %s or %s)", job, JobSuites, JobMeasure)
	}
	wz, err := filepath.Abs(wz)
	if err != nil {
		return nil, err
	}
	return &Worker{job: job, master: master, token: token, name: name, wz: wz, dir: dir, args: args}, nil
}

// Run keeps a connection to the master, waiting 1, 2, 4 ... 30 seconds between attempts. The bot goes on without one, and
// the master tells what to run as it connects again.
func (a *Worker) Run() {
	wait := time.Second
	for {
		connected, err := a.session()
		if connected {
			wait = time.Second
		}
		log.Printf("worker %s: %v; reconnecting in %s", a.name, err, wait)
		time.Sleep(wait)
		wait = min(wait*2, 30*time.Second)
	}
}

func (a *Worker) session() (bool, error) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	conn, _, err := websocket.Dial(ctx, a.master+"/ws/worker", nil)
	if err != nil {
		return false, err
	}
	defer conn.CloseNow()
	host, _ := os.Hostname()
	hello := Message{Type: MessageHello, Token: a.token, Name: a.name, Host: host, PID: os.Getpid(), Seats: runtime.GOMAXPROCS(0), Job: a.job}
	if err := wsjson.Write(ctx, conn, hello); err != nil {
		return false, err
	}
	a.mu.Lock()
	a.conn = conn
	unfit := a.unfit
	a.mu.Unlock()
	if unfit != nil {
		if err := a.send(*unfit); err != nil {
			return true, err
		}
	}
	go func() {
		ticker := time.NewTicker(heartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := a.send(Message{Type: MessageHeartbeat}); err != nil {
					_ = conn.CloseNow()
					return
				}
			}
		}
	}()

	for {
		var msg Message
		if err := wsjson.Read(ctx, conn, &msg); err != nil {
			return true, err
		}
		switch msg.Type {
		case MessageRefused:
			return false, fmt.Errorf("master refused: %s", msg.Error)
		case MessageWork:
			a.turn(msg.Work)
		}
	}
}

func (a *Worker) send(msg Message) error {
	a.mu.Lock()
	conn := a.conn
	a.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return wsjson.Write(ctx, conn, msg)
}

// turn goes over to work.
func (a *Worker) turn(work Work) {
	if work == a.work {
		return
	}
	if a.stop != nil {
		a.stop()
		<-a.ended
	}
	a.work, a.stop = work, nil
	a.mu.Lock()
	a.unfit = nil
	a.mu.Unlock()
	if work == (Work{}) {
		return
	}
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan struct{})
	a.stop, a.ended = stop, ended
	go func() {
		defer close(ended)
		a.keep(ctx, work)
		log.Printf("worker %s: code %s %s ended", a.name, work.Code, work.Run)
	}()
}

// errUnfit is that this machine cannot do the work, however often it tries.
var errUnfit = errors.New("this machine cannot run the code")

// ExitUnfit is what the bot exits with when it cannot run where it is started, as against a crash.
const ExitUnfit = 3

// keep has the bot run until ctx ends or this machine proves unfit. A crash takes only what is under way with it, so the
// bot starts again, after 1, 2, 4 ... 30 seconds.
func (a *Worker) keep(ctx context.Context, work Work) {
	log.Printf("worker %s: runs code %s %s", a.name, work.Code, work.Run)
	for wait := time.Second; ; wait = min(wait*2, 30*time.Second) {
		err := a.fetch(ctx, work.Code)
		if err == nil {
			started := time.Now()
			err = a.start(ctx, work.Code)
			if time.Since(started) > time.Minute {
				wait = time.Second
			}
		}
		if ctx.Err() != nil {
			return
		}

		log.Printf("worker %s: code %s: %v", a.name, work.Code, err)
		msg := Message{Type: MessageCrashed, Work: work, Error: err.Error()}
		if errors.Is(err, errUnfit) {
			msg.Type = MessageUnfit
			a.mu.Lock()
			a.unfit = &msg
			a.mu.Unlock()
		}
		if err := a.send(msg); err != nil {
			log.Printf("worker %s: %v", a.name, err)
		}
		if msg.Type == MessageUnfit {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// fetch lays out the code, and looks whether the data here is that it was pushed with.
func (a *Worker) fetch(ctx context.Context, id string) error {
	if a.fetched == id {
		return nil
	}
	a.fetched = ""
	if err := os.RemoveAll(a.dir); err != nil {
		return err
	}
	// The master's address is that of its websockets.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http"+strings.TrimPrefix(a.master, "ws")+"/bundle/"+id, nil)
	if err != nil {
		return err
	}
	req.Header.Set(TokenHeader, a.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("fetch the code: %s", res.Status)
	}
	if err := unpack(res.Body, a.dir); err != nil {
		return err
	}

	manifest, err := readManifest(a.dir)
	if err != nil {
		return err
	}
	have, err := dataSum(a.wz)
	if err != nil {
		return fmt.Errorf("%w: %w", errUnfit, err)
	}
	if have != manifest.Data {
		return fmt.Errorf("%w: its game data (%s) is not that the code was pushed with: %.12s here, %.12s there", errUnfit, a.wz, have, manifest.Data)
	}
	a.fetched = id
	return nil
}

// start runs the bot until it ends or ctx does.
func (a *Worker) start(ctx context.Context, id string) error {
	path, err := filepath.Abs(program(a.dir))
	if err != nil {
		return err
	}
	args := []string{"-mode", "agent", "-config", BotConfig, "-name", a.name, "-code", id}
	if a.job == JobMeasure {
		args = []string{"-mode", "play", "-config", MeasureConfig}
	}
	args = append(args, "-wz", a.wz, "-master", a.master)
	bot := exec.CommandContext(ctx, path, append(args, a.args...)...)
	bot.Dir = filepath.Join(a.dir, "bot")
	bot.Env = append(os.Environ(), TokenEnv+"="+a.token)
	tail := &tail{}
	bot.Stdout = os.Stdout
	bot.Stderr = io.MultiWriter(os.Stderr, tail)
	err = bot.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == ExitUnfit {
		return fmt.Errorf("%w\n%s", errUnfit, tail)
	}
	return fmt.Errorf("the bot ended (%v)\n%s", err, tail)
}
