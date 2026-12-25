package response

import "github.com/boyism80/fm/stream"

type ObjectState struct {
	Name  string
	State int32
}

func (p *ObjectState) Opcode() uint16 {
	return 0x6A
}

func (p *ObjectState) Serialize(writer *stream.StreamWriter) error {
	writer.WriteStr16(p.Name)
	writer.Write32(p.State)
	return nil
}

func (p *ObjectState) Deserialize(reader *stream.StreamReader) {
	p.Name = reader.ReadStr16()
	p.State = reader.Read32()
}
