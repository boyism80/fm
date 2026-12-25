package response

import "github.com/boyism80/fm/stream"

type LockScreen struct {
	Locked bool
}

func (p *LockScreen) Opcode() uint16 {
	return 0xA5
}

func (p *LockScreen) Serialize(writer *stream.StreamWriter) error {
	writer.WriteBoolean(p.Locked)
	return nil
}

func (p *LockScreen) Deserialize(reader *stream.StreamReader) {
	p.Locked = reader.ReadBool()
}
