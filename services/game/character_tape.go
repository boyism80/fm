package game

import (
	"fmt"

	"github.com/boyism80/fm/core"
	"github.com/boyism80/fm/core/clock"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/stream"
)

type recorder interface {
	Record(t *core.Tape) *core.Tape
}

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
	now := clock.Now()
	for _, entity := range ch.buffs.Entities() {
		values := entity.GetValues()
		if len(values) == 0 {
			continue
		}
		buff := SelfBuffPacket(entity.GetBuffID(), entity.RemainingDuration(now), values)
		w := stream.NewStreamWriter(stream.LittleEndian)
		if err := buff.Serialize(w); err != nil {
			t.Close()
			return err
		}
		t.Write(true, uint16(buff.Opcode()), w.Bytes())
	}
	if old := r.Record(t); old != nil {
		old.Close()
	}
	return nil
}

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
