package response

import (
	"github.com/boyism80/fm/protocol/dto"
	"github.com/boyism80/fm/stream"
)

type TriggerReactor struct {
	Reactor *dto.Reactor
	Delay   int16
	Event   uint8
	End     uint8
}

func (p *TriggerReactor) Opcode() uint16 {
	return 0xCF
}

func (p *TriggerReactor) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(p.Reactor.OID)
	writer.WriteU8(p.Reactor.State)
	writer.Write16(p.Reactor.Position.X)
	writer.Write16(p.Reactor.Position.Y)
	writer.Write16(p.Delay)
	writer.WriteU8(p.Event)
	writer.WriteU8(p.End)
	return nil
}

func (p *TriggerReactor) Deserialize(reader *stream.StreamReader) {
	p.Reactor = &dto.Reactor{OID: reader.ReadU32(), State: reader.ReadU8()}
	p.Reactor.Position.X = reader.Read16()
	p.Reactor.Position.Y = reader.Read16()
	p.Delay = reader.Read16()
	p.Event = reader.ReadU8()
	p.End = reader.ReadU8()
}
