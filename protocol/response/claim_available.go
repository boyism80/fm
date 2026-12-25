package response

import "github.com/boyism80/fm/stream"

type ClaimAvailable struct {
	Available bool
}

func (p *ClaimAvailable) Opcode() uint16 {
	return 0x23
}

func (p *ClaimAvailable) Serialize(writer *stream.StreamWriter) error {
	writer.WriteBoolean(p.Available)
	return nil
}

func (p *ClaimAvailable) Deserialize(reader *stream.StreamReader) {
	p.Available = reader.ReadBool()
}
