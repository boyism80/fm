package response

import "github.com/boyism80/fm/stream"

type LockPulley struct {
	Locked bool
}

func (p *LockPulley) Opcode() uint16 {
	return 0xDA
}

func (p *LockPulley) Serialize(writer *stream.StreamWriter) error {
	writer.WriteBoolean(p.Locked)
	return nil
}

func (p *LockPulley) Deserialize(reader *stream.StreamReader) {
	p.Locked = reader.ReadBool()
}
