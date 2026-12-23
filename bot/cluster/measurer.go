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

// Measurer stays connected to a master and plays its measurements. It knows nothing of how a run is played: it fetches
// the bot the master built for the measurement and starts it (-mode play), so it need not change with the bot.
type Measurer struct {
	master  string
	token   string
	name    string
	wz      string
	dir     string
	playing string
	stop    context.CancelFunc
	ended   chan struct{}
	mu      sync.Mutex
	conn    *websocket.Conn
	// unfit is what the master is told of a measurement this machine cannot play, nil while it can. The master is told
	// again at each connection, as the one before may have broken before it heard.
	unfit *Message
}

// NewMeasurer makes a measurer that keeps the bot it plays with in dir.
func NewMeasurer(master, token, name, wz, dir string) *Measurer {
	return &Measurer{master: master, token: token, name: name, wz: wz, dir: dir}
}

// Run keeps a connection to the master, waiting 1, 2, 4 ... 30 seconds between attempts. What it plays goes on without
// one, and the master tells what to play as it connects again.
func (a *Measurer) Run() {
	wait := time.Second
	for {
		connected, err := a.session()
		if connected {
			wait = time.Second
		}
		log.Printf("measurer %s: %v; reconnecting in %s", a.name, err, wait)
		time.Sleep(wait)
		wait = min(wait*2, 30*time.Second)
	}
}

func (a *Measurer) session() (bool, error) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	conn, _, err := websocket.Dial(ctx, a.master+"/ws/measurer", nil)
	if err != nil {
		return false, err
	}
	defer conn.CloseNow()
	host, _ := os.Hostname()
	hello := Message{Type: MessageHello, Token: a.token, Name: a.name, Host: host, PID: os.Getpid(), Seats: runtime.GOMAXPROCS(0)}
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
		case MessageMeasure:
			a.play(msg.Run)
		}
	}
}

func (a *Measurer) send(msg Message) error {
	a.mu.Lock()
	conn := a.conn
	a.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return wsjson.Write(ctx, conn, msg)
}

// play goes over to playing the measurement run, or none.
func (a *Measurer) play(run string) {
	if run == a.playing {
		return
	}
	if a.stop != nil {
		a.stop()
		<-a.ended
	}
	a.playing, a.stop = run, nil
	a.mu.Lock()
	a.unfit = nil
	a.mu.Unlock()
	if run == "" {
		return
	}
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan struct{})
	a.stop, a.ended = stop, ended
	go func() {
		defer close(ended)
		a.keepPlaying(ctx, run)
		log.Printf("measurer %s: measurement %s ended", a.name, run)
	}()
}

// errUnfit is that this machine cannot play the measurement, however often it tries.
var errUnfit = errors.New("this machine cannot play the measurement")

// ExitUnfit is what the bot exits with when it cannot play where it is started (-mode play), as against a crash.
const ExitUnfit = 3

// keepPlaying plays the measurement until ctx ends or this machine proves unfit. A run that crashes the bot takes only the
// runs under way with it, so the bot starts again, after 1, 2, 4 ... 30 seconds.
func (a *Measurer) keepPlaying(ctx context.Context, run string) {
	log.Printf("measurer %s: plays measurement %s", a.name, run)
	fetched := false
	for wait := time.Second; ; wait = min(wait*2, 30*time.Second) {
		var err error
		if !fetched {
			err = a.fetch(ctx, run)
			fetched = err == nil
		}
		if fetched {
			started := time.Now()
			err = a.start(ctx)
			if time.Since(started) > time.Minute {
				wait = time.Second
			}
		}
		if ctx.Err() != nil {
			return
		}

		log.Printf("measurer %s: measurement %s: %v", a.name, run, err)
		msg := Message{Type: MessageMeasureCrashed, Run: run, Error: err.Error()}
		if errors.Is(err, errUnfit) {
			msg.Type = MessageMeasureFailed
			a.mu.Lock()
			a.unfit = &msg
			a.mu.Unlock()
		}
		if err := a.send(msg); err != nil {
			log.Printf("measurer %s: %v", a.name, err)
		}
		if msg.Type == MessageMeasureFailed {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// fetch lays out the bot of the measurement, and looks whether the data here is that of the master.
func (a *Measurer) fetch(ctx context.Context, run string) error {
	if err := os.RemoveAll(a.dir); err != nil {
		return err
	}
	// The master's address is that of its websockets.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http"+strings.TrimPrefix(a.master, "ws")+"/bundle/"+run, nil)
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
		return fmt.Errorf("fetch the bot: %s", res.Status)
	}
	if err := unpack(res.Body, a.dir); err != nil {
		return err
	}

	want, err := os.ReadFile(filepath.Join(a.dir, stageData))
	if err != nil {
		return err
	}
	have, err := dataSum(a.wz)
	if err != nil {
		return fmt.Errorf("%w: %w", errUnfit, err)
	}
	if have != string(want) {
		return fmt.Errorf("%w: its game data (%s) is not that of the dashboard: %s here, %s there", errUnfit, a.wz, have[:12], want[:12])
	}
	return nil
}

// start runs the bot of the measurement until it ends or ctx does.
func (a *Measurer) start(ctx context.Context) error {
	program, err := filepath.Abs(filepath.Join(a.dir, programPath(runtime.GOOS, runtime.GOARCH)))
	if err != nil {
		return err
	}
	bot := exec.CommandContext(ctx, program, "-mode", "play", "-config", stageConfig, "-wz", a.wz, "-master", a.master)
	bot.Dir = filepath.Join(a.dir, "bot")
	bot.Env = append(os.Environ(), TokenEnv+"="+a.token)
	tail := &tail{}
	bot.Stderr = io.MultiWriter(os.Stderr, tail)
	err = bot.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == ExitUnfit {
		return fmt.Errorf("%w\n%s", errUnfit, tail)
	}
	return fmt.Errorf("the bot ended (%v)\n%s", err, tail)
}
