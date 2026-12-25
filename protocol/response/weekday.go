package response

import (
	"time"

	"github.com/boyism80/fm/stream"
)

type Weekday struct {
	Weekday time.Weekday
}

func (p *Weekday) Opcode() uint16 {
	return 0x43
}

func (p *Weekday) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU16(uint16(p.Weekday))
	writer.WriteU16(0)
	return nil
}

func (p *Weekday) Deserialize(reader *stream.StreamReader) {
	p.Weekday = time.Weekday(reader.ReadU16())
	reader.ReadU16()
}
