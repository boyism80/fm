package game

import (
	"fmt"

	"github.com/boyism80/fm/core"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/stream"
)

// recorder is a client that can put its packets on a tape (core.BaseClient.Record).
type recorder interface {
	Record(t *core.Tape) *core.Tape
}

// StartTape records the character's packets on a new tape at path, as a load bot records its own (core.Tape), to set a
// player's hunt beside the bot's. The tape opens with the character as a login gives it, written on the tape only, so
// the bot that reads it starts from the whole character. A tape already running ends.
func (ch *Character) StartTape(path string) error {
	r, ok := ch.sendable.(recorder)
	if !ok {
		return fmt.Errorf("the character's client records no packets")
	}
	t, err := core.OpenTape(path)
	if err != nil {
		return err
	}
	login := &response.Login{FieldKey: ch.FieldKey(), CharacterInfo: response.CharacterInfo{Character: ch.BuildFullS2C()}}
	w := stream.NewStreamWriter(stream.LittleEndian)
	if err := login.Serialize(w); err != nil {
		t.Close()
		return err
	}
	t.Write(true, uint16(login.Opcode()), w.Bytes())
	if old := r.Record(t); old != nil {
		old.Close()
	}
	return nil
}

// StopTape ends the tape the character's packets go on and returns where it is, "" when none was running.
func (ch *Character) StopTape() string {
	r, ok := ch.sendable.(recorder)
	if !ok {
		return ""
	}
	t := r.Record(nil)
	if t == nil {
		return ""
	}
	t.Close()
	return t.Path()
}
