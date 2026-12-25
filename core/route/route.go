package route

import "github.com/asynkron/protoactor-go/actor"

type Envelope struct {
	CorrelationID    uint64
	CharacterID      uint32
	DeadlineUnixNano int64
	Caller           *actor.PID
	Inner            interface{}
}

type Result struct {
	CorrelationID uint64
	OK            bool
	Reason        string
}
