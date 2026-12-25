package cluster

const TokenHeader = "X-Agent-Token"

const (
	MessageHello         = "hello"
	MessageWelcome       = "welcome"
	MessageRefused       = "refused"
	MessageHeartbeat     = "heartbeat"
	MessageRunSuite      = "run_suite"
	MessageSuiteStarted  = "suite_started"
	MessageSuiteFinished = "suite_finished"
	MessageStop          = "stop"
	MessageQuit          = "quit"
	MessageWork          = "work"
	MessageCrashed       = "crashed"
	MessageUnfit         = "unfit"
)

type Message struct {
	Type string `json:"type"`

	Token string `json:"token,omitempty"`
	Name  string `json:"name,omitempty"`
	Host  string `json:"host,omitempty"`
	PID   int    `json:"pid,omitempty"`
	Seats int    `json:"seats,omitempty"`
	Code  string `json:"code,omitempty"`
	Job   string `json:"job,omitempty"`
	Work  Work   `json:"work,omitzero"`

	AgentID  int    `json:"agent_id,omitempty"`
	SeatBase int    `json:"seat_base,omitempty"`
	Error    string `json:"error,omitempty"`

	Run       string `json:"run,omitempty"`
	Bots      string `json:"bots,omitempty"`
	Suite     string `json:"suite,omitempty"`
	Serial    bool   `json:"serial,omitempty"`
	TimeoutMs int    `json:"timeout_ms,omitempty"`
	Seat      int    `json:"seat,omitempty"`

	Title    string   `json:"title,omitempty"`
	State    string   `json:"state,omitempty"`
	Infra    bool     `json:"infra,omitempty"`
	Failures []string `json:"failures,omitempty"`
	Log      []string `json:"log,omitempty"`
	Seconds  float64  `json:"seconds,omitempty"`
}

type LoadReport struct {
	Run  string      `json:"run"`
	Bots []OnlineBot `json:"bots"`
}

type OnlineBot struct {
	Name     string `json:"name"`
	Level    uint8  `json:"level"`
	Class    uint16 `json:"class"`
	Map      uint32 `json:"map"`
	MapName  string `json:"map_name"`
	X        int16  `json:"x"`
	Y        int16  `json:"y"`
	HP       uint16 `json:"hp"`
	MaxHP    uint16 `json:"max_hp"`
	Activity string `json:"activity"`
	Channel  int    `json:"channel"`
	Ground   uint32 `json:"ground"`
}
