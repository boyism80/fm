package response

import "github.com/boyism80/fm/stream"

type PetFoodRefused struct {
	Inedible bool
}

func (*PetFoodRefused) Opcode() uint16 { return 0x3B }

func (p *PetFoodRefused) Serialize(writer *stream.StreamWriter) error {
	writer.WriteBoolean(p.Inedible)
	return nil
}

func (p *PetFoodRefused) Deserialize(reader *stream.StreamReader) {
	p.Inedible = reader.ReadBool()
}
