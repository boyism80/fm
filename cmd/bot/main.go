package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/asynkron/protoactor-go/actor"
	botactor "github.com/boyism80/fm/bot/actor"
	"github.com/boyism80/fm/bot/cluster"
	"github.com/boyism80/fm/bot/load"
	"github.com/boyism80/fm/common/config"
	coreactor "github.com/boyism80/fm/core/actor"
	"github.com/boyism80/fm/core/luax"
	"github.com/boyism80/fm/maple/wz"
)

func main() {
	host, _ := os.Hostname()
	var (
		help     = flag.Bool("help", false, "Show help and example bot YAML layout")
		mode     = flag.String("mode", "integration", "Run mode: integration, master, agent, load, sim, measure, play, measurer, outfit or study")
		cfgPath  = flag.String("config", "config/bot.yaml", "Path to bot YAML (default: config/bot.yaml)")
		filter   = flag.String("filter", "", "Run suites whose name contains this substring")
		seats    = flag.Int("seats", -1, "Override config seats when >= 0")
		junit    = flag.String("junit", "", "Write JUnit XML to this path")
		listen   = flag.String("listen", "127.0.0.1:8090", "Master: dashboard and agent address")
		runs     = flag.String("runs", "out/runs", "Master: run history directory")
		agents   = flag.String("agents", "", "Master: address for the agents of other machines, which need the token; the dashboard is not served there")
		token    = flag.String("token", os.Getenv(cluster.TokenEnv), "Master and agent: agent token (or "+cluster.TokenEnv+"); without one the master takes only local agents")
		master   = flag.String("master", "ws://127.0.0.1:8090", "Agent, measurer and load: master address; a load run lists its bots on its dashboard")
		name     = flag.String("name", host, "Agent and measurer: name shown on the dashboard")
		tapes    = flag.String("tapes", "", "Study: comma-separated tapes of players' hunts (the game server's /사냥시작)")
		botTapes = flag.String("bot-tapes", "", "Study: comma-separated tapes of load bots' hunts (load.record), read beside -tapes")
	)
	budget := flag.Duration("budget", 10*time.Minute, "Measure: how long to go on")
	serve := flag.String("serve", "", "Measure: address to take the processes that play the runs on (-mode play), instead of playing them")
	measureCfg := flag.String("measure", "../config/bot-measure.yaml", "Master: path to the bot YAML measurements start with")
	measures := flag.String("measures", "out/measure/runs", "Master: measurement history directory")
	wzPath := flag.String("wz", "", "Override config wz_path when not empty")
	flag.Parse()

	if *help {
		flag.Usage()
		log.Println("\nMapleStory Bot")
		log.Println("Runtime options are read from a bot YAML file.")
		log.Println("If the file is not in cwd, the binary directory and parents of cwd are searched.")
		log.Println("\nExample config/bot.yaml:")
		log.Println(strings.TrimSpace(`
login:
  host: "127.0.0.1"
  port: 8484
world_id: 0
channel: 0
seats: 3
password: "bot-pass"
timeout_ms: 10000
suite_timeout_ms: 180000
script_dir: "script/integration"
wz_path: "resources/wz"
`))
		log.Println("Notes:")
		log.Println("  - channel and world_id are 0-based. 0 is a valid channel.")
		log.Println("  - seats is the parallel suite limit and the instance slot count.")
		log.Println("  - -seats overrides seats when the flag is >= 0.")
		log.Println("  - run from bot: suites load script/integration relative to cwd.")
		log.Println("  - master and agent re-read a changed script on the next suite, so edits apply without a restart.")
		log.Println("\nExample usage (cwd bot):")
		log.Println("  go run ../cmd/bot -mode integration -config config/bot.yaml")
		log.Println("  go run ../cmd/bot -mode integration -filter npc_ -seats 3 -junit out/bot.xml")
		log.Println("  go run ../cmd/bot -mode master -listen 127.0.0.1:8090   (then open http://127.0.0.1:8090)")
		log.Println("  go run ../cmd/bot -mode agent -master ws://127.0.0.1:8090 -name agent-1 -seats 4")
		log.Println("  go run ../cmd/bot -mode measurer -master ws://127.0.0.1:8090 -wz ../resources/wz   (plays the measurements the dashboard starts)")
		return
	}

	if *mode == "measurer" {
		cluster.NewMeasurer(*master, *token, *name, *wzPath, filepath.Join(os.TempDir(), "fm-measurer")).Run()
	}

	cfgFile, err := config.FindConfigFilePath(*cfgPath)
	if err != nil {
		log.Printf("Config: %v", err)
		os.Exit(2)
	}
	log.Printf("Using config file: %s", cfgFile)

	cfg, err := config.LoadBot(cfgFile)
	if err != nil {
		log.Printf("Config: %v", err)
		os.Exit(2)
	}
	if *seats >= 0 {
		cfg.Seats = *seats
	}
	if *wzPath != "" {
		cfg.WzPath = *wzPath
	}
	if err := cfg.Validate(); err != nil {
		log.Printf("Config: %v", err)
		os.Exit(2)
	}

	switch *mode {
	case "integration":
		os.Exit(runIntegration(cfg, *filter, *junit))
	case "master":
		os.Exit(runMaster(cfg, *listen, *agents, *token, *runs, *measureCfg, *measures))
	case "agent":
		os.Exit(runAgent(cfg, *master, *token, *name))
	case "load":
		os.Exit(runLoad(cfg, *master, *token))
	case "sim":
		os.Exit(runSim(cfg))
	case "measure":
		os.Exit(runMeasure(cfg, *budget, *serve))
	case "play":
		os.Exit(runPlay(cfg, *master, *token))
	case "outfit":
		os.Exit(runOutfit(cfg))
	case "study":
		os.Exit(runStudy(cfg, *tapes, *botTapes))
	default:
		log.Printf("unknown mode %q (want integration, master, agent, load, sim, measure, play, measurer, outfit or study)", *mode)
		os.Exit(2)
	}
}

func runIntegration(cfg *config.Bot, filter, junit string) int {
	log.Printf("integration: login=%s world=%d channel=%d seats=%d timeout_ms=%d",
		fmt.Sprintf("%s:%d", cfg.Login.Host, cfg.Login.Port),
		cfg.WorldID,
		cfg.Channel,
		cfg.Seats,
		cfg.TimeoutMs,
	)

	resources := loadWz(cfg)
	if resources == nil {
		return 2
	}

	done := make(chan int, 1)
	system := coreactor.NewActorSystem()
	system.GetRoot().Spawn(actor.PropsFromProducer(func() actor.Actor {
		return botactor.NewRunnerActor(cfg, resources, filter, junit, done)
	}))
	return <-done
}

func runLoad(cfg *config.Bot, master, token string) int {
	resources := loadWz(cfg)
	if resources == nil {
		return 2
	}
	world := load.NewWorld(resources, cfg.GameScriptDir, cfg.Load.Rates)
	if err := world.ReadLore(cfg.Load.Lore); err != nil {
		log.Printf("load: lore: %v", err)
		return 2
	}
	brain, err := load.NewBrain(cfg.Load.BrainDir, cfg.Load.Variant, cfg.Load.FerryWarp, cfg.Load.TravelWarp, world)
	if err != nil {
		log.Printf("load: brain: %v", err)
		return 2
	}

	done := make(chan int, 1)
	system := coreactor.NewActorSystem()
	system.GetRoot().Spawn(actor.PropsFromProducer(func() actor.Actor {
		return load.NewRunner(cfg, resources, brain, master, token, done)
	}))
	code := <-done
	if err := world.SaveLore(); err != nil {
		log.Printf("load: lore: %v", err)
	}
	return code
}

func runSim(cfg *config.Bot) int {
	resources := loadWz(cfg)
	if resources == nil {
		return 2
	}
	world := load.NewWorld(resources, cfg.GameScriptDir, cfg.Load.Rates)
	if err := world.ReadLore(cfg.Load.Lore); err != nil {
		log.Printf("sim: lore: %v", err)
		return 2
	}
	brain, err := load.NewBrain(cfg.Load.BrainDir, cfg.Load.Variant, cfg.Load.FerryWarp, cfg.Load.TravelWarp, world)
	if err != nil {
		log.Printf("sim: brain: %v", err)
		return 2
	}
	if err := load.RunSim(cfg, resources, brain); err != nil {
		log.Printf("sim: %v", err)
		return 2
	}
	if err := world.SaveLore(); err != nil {
		log.Printf("sim: lore: %v", err)
		return 2
	}
	return 0
}

func newPlayer(cfg *config.Bot) *load.Player {
	resources := loadWz(cfg)
	if resources == nil {
		return nil
	}
	brain, err := load.NewBrain(cfg.Load.BrainDir, cfg.Load.Variant, cfg.Load.FerryWarp, cfg.Load.TravelWarp, load.NewWorld(resources, cfg.GameScriptDir, cfg.Load.Rates))
	if err != nil {
		log.Printf("measure: brain: %v", err)
		return nil
	}
	player, err := load.NewPlayer(cfg, resources, brain)
	if err != nil {
		log.Printf("measure: %v", err)
		return nil
	}
	return player
}

// runMeasure measures by itself, or where serve is not empty with the processes that connect there: it then writes its
// address and as it ends its report to the standard output, and ends early when the standard input closes.
func runMeasure(cfg *config.Bot, budget time.Duration, serve string) int {
	out := os.Stdout
	if serve != "" {
		// What the loaders print goes with the log.
		os.Stdout = os.Stderr
	}
	player := newPlayer(cfg)
	if player == nil {
		return 2
	}
	if serve == "" {
		if err := load.RunMeasure(player, budget); err != nil {
			log.Printf("measure: %v", err)
			return 2
		}
		return 0
	}

	listener, err := net.Listen("tcp", serve)
	if err != nil {
		log.Printf("measure: %v", err)
		return 2
	}
	stop := make(chan struct{})
	go func() {
		defer close(stop)
		_, _ = io.Copy(io.Discard, os.Stdin)
	}()
	fmt.Fprintln(out, listener.Addr())
	report, err := load.ServeMeasure(player, budget, listener, stop)
	if report != nil {
		_ = json.NewEncoder(out).Encode(report)
	}
	if err != nil {
		log.Printf("measure: %v", err)
		return 2
	}
	return 0
}

func runPlay(cfg *config.Bot, master, token string) int {
	player := newPlayer(cfg)
	if player == nil {
		return cluster.ExitUnfit
	}
	load.JoinMeasure(player, master+"/ws/play", token)
	return 0
}

func runOutfit(cfg *config.Bot) int {
	resources := loadWz(cfg)
	if resources == nil {
		return 2
	}
	brain, err := load.NewBrain(cfg.Load.BrainDir, cfg.Load.Variant, cfg.Load.FerryWarp, cfg.Load.TravelWarp, load.NewWorld(resources, cfg.GameScriptDir, cfg.Load.Rates))
	if err != nil {
		log.Printf("outfit: brain: %v", err)
		return 2
	}
	if err := load.Outfit(cfg, resources, brain); err != nil {
		log.Printf("outfit: %v", err)
		return 2
	}
	return 0
}

func runStudy(cfg *config.Bot, tapes, botTapes string) int {
	var players, bots []string
	if tapes != "" {
		players = strings.Split(tapes, ",")
	}
	if botTapes != "" {
		bots = strings.Split(botTapes, ",")
	}
	if len(players)+len(bots) == 0 {
		log.Printf("study: -tapes and -bot-tapes are empty")
		return 2
	}
	resources := loadWz(cfg)
	if resources == nil {
		return 2
	}
	if err := load.StudyTapes(cfg, resources, players, bots, os.Stdout); err != nil {
		log.Printf("study: %v", err)
		return 2
	}
	return 0
}

func runMaster(cfg *config.Bot, listen, agents, token, runs, measure, measures string) int {
	luax.SetRecompileChanged(true)
	resources := loadWz(cfg)
	if resources == nil {
		return 2
	}

	m := cluster.NewMaster(cfg, resources, runs, token, measure, measures)
	log.Printf("master: dashboard http://%s, agents ws://%s/ws/agent", listen, listen)
	if err := m.ListenAndServe(listen, agents); err != nil {
		log.Printf("master: %v", err)
		return 2
	}
	return 0
}

func runAgent(cfg *config.Bot, master, token, name string) int {
	luax.SetRecompileChanged(true)
	log.Printf("agent %s: login=%s:%d seats=%d", name, cfg.Login.Host, cfg.Login.Port, cfg.Seats)
	resources := loadWz(cfg)
	if resources == nil {
		return 2
	}

	system := coreactor.NewActorSystem()
	cluster.NewAgent(cfg, resources, system.GetRoot(), master, token, name).Run()
	return 0
}

func loadWz(cfg *config.Bot) *wz.Resources {
	log.Printf("loading wz %s", cfg.WzPath)
	resources := wz.NewResources(cfg.WzPath)
	if resources == nil {
		log.Printf("failed to load wz %s", cfg.WzPath)
	}
	return resources
}
