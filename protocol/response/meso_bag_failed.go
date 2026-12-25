package response

import "github.com/boyism80/fm/stream"

type MesoBagFailed struct{}

func (p *MesoBagFailed) Opcode() uint16 {
	return 0x9B
}

func (p *MesoBagFailed) Serialize(writer *stream.StreamWriter) error {
	return nil
}

func (p *MesoBagFailed) Deserialize(reader *stream.StreamReader) {
}
