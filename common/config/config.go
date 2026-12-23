package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"gopkg.in/yaml.v3"
)

func FindConfigFilePath(p string) (string, error) {
	try := func(abs string) (string, bool) {
		st, err := os.Stat(abs)
		if err != nil || st.IsDir() {
			return "", false
		}
		out, err := filepath.Abs(abs)
		if err != nil {
			return abs, true
		}
		return out, true
	}

	if filepath.IsAbs(p) {
		if s, ok := try(p); ok {
			return s, nil
		}
		return "", fmt.Errorf("config file %q not found", p)
	}

	if wd, err := os.Getwd(); err == nil {
		if s, ok := try(filepath.Join(wd, p)); ok {
			return s, nil
		}
	}

	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		if s, ok := try(filepath.Join(exeDir, p)); ok {
			return s, nil
		}
	}

	wd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("config file %q: getwd: %w", p, err)
	}
	for dir := wd; ; dir = filepath.Dir(dir) {
		if s, ok := try(filepath.Join(dir, p)); ok {
			return s, nil
		}
		next := filepath.Dir(dir)
		if next == dir {
			break
		}
	}

	return "", fmt.Errorf("config file %q not found (cwd=%q; try -config with a full path)", p, wd)
}

type InternalEndpoint struct {
	Host                     string `yaml:"host"`
	Port                     int    `yaml:"port"`
	TimeoutSeconds           int    `yaml:"timeout"`
	HeartbeatIntervalSeconds int    `yaml:"heartbeat_interval_seconds"`
}

func (e InternalEndpoint) GRPCAddr() string {
	if e.Host == "" || e.Port == 0 {
		return ""
	}
	return e.Host + ":" + strconv.Itoa(e.Port)
}

type RabbitMQEndpoint struct {
	IP    string `yaml:"ip"`
	Port  int    `yaml:"port"`
	UID   string `yaml:"uid"`
	PWD   string `yaml:"pwd"`
	VHost string `yaml:"vhost"`
}

func (e RabbitMQEndpoint) Enabled() bool {
	return e.IP != "" && e.Port > 0
}

func (e *RabbitMQEndpoint) fillDefaults() {
	if e.IP == "" {
		e.IP = "127.0.0.1"
	}
	if e.Port == 0 {
		e.Port = 5672
	}
	if e.UID == "" {
		e.UID = "guest"
	}
	if e.PWD == "" {
		e.PWD = "guest"
	}
	if e.VHost == "" {
		e.VHost = "/fm"
	}
}

func (e RabbitMQEndpoint) AMQPURL() string {
	if !e.Enabled() {
		return ""
	}
	return "amqp://" + e.UID + ":" + e.PWD + "@" + e.IP + ":" + strconv.Itoa(e.Port) + "/" + e.VHost
}

type Login struct {
	Host                        string           `yaml:"host"`
	Port                        int              `yaml:"port"`
	InitialRole                 int              `yaml:"initial_role"`
	LoginInstanceID             string           `yaml:"login_instance_id"`
	Internal                    InternalEndpoint `yaml:"internal"`
	RabbitMQ                    RabbitMQEndpoint `yaml:"rabbitmq"`
	CatalogRetryIntervalSeconds int              `yaml:"catalog_retry_interval_seconds"`
	CatalogRetryMaxAttempts     int              `yaml:"catalog_retry_max_attempts"`
}

type Game struct {
	Host                  string           `yaml:"host"`
	Port                  int              `yaml:"port"`
	ChannelId             int              `yaml:"channel_id"`
	WzPath                string           `yaml:"wz_path"`
	World                 string           `yaml:"world"`
	WorldId               int              `yaml:"world_id"`
	MaxPlayers            int              `yaml:"max_players"`
	Rate                  GameRates        `yaml:"rate"`
	Internal              InternalEndpoint `yaml:"internal"`
	RabbitMQ              RabbitMQEndpoint `yaml:"rabbitmq"`
	HighRate              bool             `yaml:"high_rate"`
	Dev                   bool             `yaml:"dev"`
	Lua                   GameLuaConfig    `yaml:"lua"`
	Duey                  GameDueyConfig   `yaml:"duey"`
	AntiCheat             GameAntiCheat    `yaml:"anticheat"`
	SettleIntervalSeconds int              `yaml:"settle_interval_seconds"`
}

type GameRates struct {
	Exp  int `yaml:"exp"`
	Drop int `yaml:"drop"`
	Meso int `yaml:"meso"`
}

type GameLuaConfig struct {
	AlwaysReload bool `yaml:"always_reload"`
}

type GameDueyConfig struct {
	IdentityPrompt bool `yaml:"identity_prompt"`
}

type GameAntiCheat struct {
	Threshold          int                             `yaml:"threshold"`
	Action             string                          `yaml:"action"`
	LagRTTMilliseconds int                             `yaml:"lag_rtt_ms"`
	LagWeight          float64                         `yaml:"lag_weight"`
	Offenses           map[string]GameAntiCheatOffense `yaml:"offenses"`
}

type GameAntiCheatOffense struct {
	Points          int `yaml:"points"`
	ValiditySeconds int `yaml:"validity_seconds"`
}

func LoadLogin(path string) (*Login, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %q: %w", path, err)
	}
	var l Login
	if err := yaml.Unmarshal(data, &l); err != nil {
		return nil, fmt.Errorf("parse config %q: %w", path, err)
	}
	if l.Host == "" {
		l.Host = "0.0.0.0"
	}
	if l.Port == 0 {
		l.Port = 8484
	}
	if l.CatalogRetryIntervalSeconds <= 0 {
		l.CatalogRetryIntervalSeconds = 2
	}
	if l.CatalogRetryMaxAttempts <= 0 {
		l.CatalogRetryMaxAttempts = 30
	}
	l.RabbitMQ.fillDefaults()
	return &l, nil
}

type CashShop struct {
	Host       string           `yaml:"host"`
	Port       int              `yaml:"port"`
	CashShopID int              `yaml:"cash_shop_id"`
	WorldID    int              `yaml:"world_id"`
	WzPath     string           `yaml:"wz_path"`
	Internal   InternalEndpoint `yaml:"internal"`
}

func LoadCashShop(path string) (*CashShop, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %q: %w", path, err)
	}
	var c CashShop
	if err := yaml.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("parse config %q: %w", path, err)
	}
	if c.Host == "" {
		c.Host = "0.0.0.0"
	}
	if c.Port == 0 {
		c.Port = 8596
	}
	if c.WzPath == "" {
		c.WzPath = "resources/wz"
	}
	return &c, nil
}

func LoadGame(path string) (*Game, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %q: %w", path, err)
	}
	var g Game
	if err := yaml.Unmarshal(data, &g); err != nil {
		return nil, fmt.Errorf("parse config %q: %w", path, err)
	}
	if g.Host == "" {
		g.Host = "0.0.0.0"
	}
	if g.Port == 0 {
		g.Port = 8485
	}
	if g.WzPath == "" {
		g.WzPath = "resources/wz"
	}
	if g.World == "" {
		g.World = "Scania"
	}
	if g.MaxPlayers == 0 {
		g.MaxPlayers = 1000
	}
	if g.Rate.Exp == 0 {
		g.Rate.Exp = 100
	}
	if g.Rate.Drop == 0 {
		g.Rate.Drop = 10
	}
	if g.Rate.Meso == 0 {
		g.Rate.Meso = 1
	}
	if g.AntiCheat.Threshold <= 0 {
		g.AntiCheat.Threshold = 100
	}
	if g.AntiCheat.Action == "" {
		g.AntiCheat.Action = "notify"
	}
	if g.AntiCheat.LagRTTMilliseconds <= 0 {
		g.AntiCheat.LagRTTMilliseconds = 300
	}
	if g.AntiCheat.LagWeight <= 0 {
		g.AntiCheat.LagWeight = 0.5
	}
	g.RabbitMQ.fillDefaults()
	return &g, nil
}

type BotLogin struct {
	Host string `yaml:"host"`
	Port int    `yaml:"port"`
}

type Bot struct {
	Login          BotLogin   `yaml:"login"`
	WorldID        int        `yaml:"world_id"`
	Channel        int        `yaml:"channel"`
	Seats          int        `yaml:"seats"`
	Password       string     `yaml:"password"`
	TimeoutMs      int        `yaml:"timeout_ms"`
	SuiteTimeoutMs int        `yaml:"suite_timeout_ms"`
	ScriptDir      string     `yaml:"script_dir"`
	GameScriptDir  string     `yaml:"game_script_dir"`
	ReportDir      string     `yaml:"report_dir"`
	WzPath         string     `yaml:"wz_path"`
	Load           BotLoad    `yaml:"load"`
	Sim            BotSim     `yaml:"sim"`
	Measure        BotMeasure `yaml:"measure"`
}

// BotSim is a run of the load profiles' bots against a server in the bot's own process, at a clock of its own, once
// for each seed: the bot of the i-th profile is the character a live run recorded on Tapes[i] (BotLoad.Record), and
// the server answers after LatencyMs. The server also learns from BuffTapes what a skill gives that a profile's own tape
// never shows, as a player's hunt that began already buffed does not.
type BotSim struct {
	Tapes       []string `yaml:"tapes"`
	BuffTapes   []string `yaml:"buff_tapes"`
	DurationSec int      `yaml:"duration_sec"`
	Seeds       []uint64 `yaml:"seeds"`
	LatencyMs   int      `yaml:"latency_ms"`
}

// BotMeasure is what the measure mode plays in the simulator (BotSim's latency and buff tapes): each character on every
// ground up to its level, with every order of SP its class has and every worth of a refill, one run after another until
// the time given is up. Each run is a line of Store, which the next one goes on from; the lines of another Version, as a
// change of the bot's play makes them, are left out of it.
type BotMeasure struct {
	Store      string             `yaml:"store"`
	Version    string             `yaml:"version"`
	Characters []MeasureCharacter `yaml:"characters"`
	// Orders are the orders of SP by the class they start from: a character is measured with those of every class it
	// went through, and with the bot's own plan.
	Orders map[uint16][]MeasureOrder `yaml:"orders"`
	// Refills are the seconds of hunting a bar of HP and of MP is worth to the bot: the more, the more it spares them.
	Refills []float64 `yaml:"refills"`
	// A run hunts SettleSec for the ground to fill and the bot to settle in, and is measured for PlaySec after that.
	SettleSec int `yaml:"settle_sec"`
	PlaySec   int `yaml:"play_sec"`
}

// MeasureCharacter is a character to measure: the one recorded on Tape.
type MeasureCharacter struct {
	Class uint16 `yaml:"class"`
	Level uint8  `yaml:"level"`
	Tape  string `yaml:"tape"`
}

// MeasureOrder is an order a player puts SP in, as skill:level steps (BotProfile.Order).
type MeasureOrder struct {
	Name  string   `yaml:"name"`
	Steps []string `yaml:"steps"`
}

// BotLoad is a load run: bots join at SpawnPerSecond and play on their own for DurationSec.
type BotLoad struct {
	SpawnPerSecond float64 `yaml:"spawn_per_second"`
	DurationSec    int     `yaml:"duration_sec"`
	BrainDir       string  `yaml:"brain_dir"`
	Variant        string  `yaml:"variant"`
	// FerryWarp crosses the sea by the GM map command at the ship's gate instead of boarding and waiting out the
	// voyage, so a watched run does not sit through the timetable.
	FerryWarp bool `yaml:"ferry_warp"`
	// TravelWarp takes every trip by the GM map command, so a run that measures hunting does not sit through the
	// walks; the bot still weighs the walks when it chooses where to go.
	TravelWarp bool `yaml:"travel_warp"`
	// Rates are the game server's exp, drop and meso rates (its rate.exp, rate.drop and rate.meso), which a player
	// knows of the server it plays on: they weigh what a ground's kills give and drop.
	Rates    BotRates     `yaml:"rates"`
	Profiles []BotProfile `yaml:"profiles"`
	// Lore is the file that keeps what bots of each class found hunting each ground: a run reads it as it starts and
	// adds what its bots find as it ends. None is kept where it is empty.
	Lore string `yaml:"lore"`
	// Record writes every packet each bot sends and receives, with its time, to <report_dir>/<bot name>.tape.
	Record bool `yaml:"record"`
}

// BotRates are a server's exp rate, which multiplies the exp of every kill, its drop rate, which multiplies the
// chance of every drop row up to a sure drop, and its meso rate, which multiplies each meso drop (Mob drops in the
// game server).
type BotRates struct {
	Exp  float64 `yaml:"exp"`
	Drop float64 `yaml:"drop"`
	Meso float64 `yaml:"meso"`
}

// BotProfile is a group of bots that start as one character; profiles that name the same crew form parties of one
// bot from each, in order. A profile has class, level, meso, the town it starts in, the channel it plays on when not
// the config's, the one ground its bots hunt when it pins one, items by id:count, and skills by id:level. Invincible
// has the server take no HP of its bots when hit (the admin command 무적), and Carry gives its bots items by id:count on
// top of what they start with, as the Power Elixirs a player recorded so carries, so a run compares with the recording.
// Wealth is how much its bots spend on their gear, from 0 to 1: 0 wears only what costs nothing, 0.5 spends what
// hunting to their level earns, and 1 wears the best of anything the world gives. Order is the order its bots put SP in,
// as skill:level steps, each raised as soon as the class can; what it leaves over goes where the bot plans it. MesoTime
// is the seconds of hunting a meso is worth on the ground it pins, when not what the bot would find it to be.
type BotProfile struct {
	Count      int      `yaml:"count"`
	Crew       string   `yaml:"crew"`
	Class      uint16   `yaml:"class"`
	Level      uint8    `yaml:"level"`
	Meso       int      `yaml:"meso"`
	Map        uint32   `yaml:"map"`
	Channel    *int     `yaml:"channel"`
	Ground     uint32   `yaml:"ground"`
	Items      []string `yaml:"items"`
	Skills     []string `yaml:"skills"`
	Invincible bool     `yaml:"invincible"`
	Carry      []string `yaml:"carry"`
	Wealth     float64  `yaml:"wealth"`
	Order      []string `yaml:"order"`
	MesoTime   float64  `yaml:"meso_time"`
}

func LoadBot(path string) (*Bot, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %q: %w", path, err)
	}
	var b Bot
	if err := yaml.Unmarshal(data, &b); err != nil {
		return nil, fmt.Errorf("parse config %q: %w", path, err)
	}
	if b.Login.Host == "" {
		b.Login.Host = "127.0.0.1"
	}
	if b.Login.Port == 0 {
		b.Login.Port = 8484
	}
	if b.Seats == 0 {
		b.Seats = 3
	}
	if b.Password == "" {
		b.Password = "bot-pass"
	}
	if b.TimeoutMs == 0 {
		b.TimeoutMs = 10000
	}
	if b.SuiteTimeoutMs == 0 {
		b.SuiteTimeoutMs = 180000
	}
	if b.ScriptDir == "" {
		b.ScriptDir = "script/integration"
	}
	if b.GameScriptDir == "" {
		b.GameScriptDir = "../services/game/script"
	}
	if b.ReportDir == "" {
		b.ReportDir = "out"
	}
	if b.Load.Rates.Exp == 0 {
		b.Load.Rates.Exp = 1
	}
	if b.Load.Rates.Drop == 0 {
		b.Load.Rates.Drop = 1
	}
	if b.Load.Rates.Meso == 0 {
		b.Load.Rates.Meso = 1
	}
	if b.WzPath == "" {
		b.WzPath = "resources/wz"
	}
	if err := b.Validate(); err != nil {
		return nil, fmt.Errorf("config %q: %w", path, err)
	}
	return &b, nil
}

func (b *Bot) Validate() error {
	if b.Login.Host == "" {
		return fmt.Errorf("login.host is empty")
	}
	if b.Login.Port <= 0 {
		return fmt.Errorf("login.port must be positive")
	}
	if b.WorldID < 0 {
		return fmt.Errorf("world_id must be >= 0")
	}
	if b.Channel < 0 {
		return fmt.Errorf("channel must be >= 0")
	}
	if b.Seats < 1 {
		return fmt.Errorf("seats must be >= 1")
	}
	if b.Password == "" {
		return fmt.Errorf("password is empty")
	}
	if b.TimeoutMs <= 0 {
		return fmt.Errorf("timeout_ms must be positive")
	}
	if b.SuiteTimeoutMs <= 0 {
		return fmt.Errorf("suite_timeout_ms must be positive")
	}
	if b.ScriptDir == "" {
		return fmt.Errorf("script_dir is empty")
	}
	if b.WzPath == "" {
		return fmt.Errorf("wz_path is empty")
	}
	return nil
}
