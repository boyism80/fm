package response

import "github.com/boyism80/fm/stream"

type CheckPetHP struct {
	Loss uint32
}

func (p *CheckPetHP) Opcode() uint16 {
	return 0x9D
}

func (p *CheckPetHP) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(p.Loss)
	return nil
}

func (p *CheckPetHP) Deserialize(reader *stream.StreamReader) {
	p.Loss = reader.ReadU32()
}
