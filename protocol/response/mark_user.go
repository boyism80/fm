package response

import "github.com/boyism80/fm/stream"

type MarkUser struct {
	ID   uint32
	Name string
	X    int32
	Y    int32
}

func (p *MarkUser) Opcode() uint16 {
	return 0x6D
}

func (p *MarkUser) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(1)
	writer.WriteU32(p.ID)
	writer.WriteBoolean(false)
	writer.WriteStr16(p.Name)
	writer.Write32(p.X)
	writer.Write32(p.Y)
	return nil
}

func (p *MarkUser) Deserialize(reader *stream.StreamReader) {
	reader.ReadU32()
	p.ID = reader.ReadU32()
	reader.ReadBool()
	p.Name = reader.ReadStr16()
	p.X = reader.Read32()
	p.Y = reader.Read32()
}
