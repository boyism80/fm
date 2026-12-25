package response

import "github.com/boyism80/fm/stream"

type ClaimHours struct {
	Begin uint8
	End   uint8
}

func (p *ClaimHours) Opcode() uint16 {
	return 0x22
}

func (p *ClaimHours) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(p.Begin)
	writer.WriteU8(p.End)
	return nil
}

func (p *ClaimHours) Deserialize(reader *stream.StreamReader) {
	p.Begin = reader.ReadU8()
	p.End = reader.ReadU8()
}
