package response

import "github.com/boyism80/fm/stream"

type MesoBagOpened struct {
	Meso uint32
}

func (p *MesoBagOpened) Opcode() uint16 {
	return 0x9A
}

func (p *MesoBagOpened) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(p.Meso)
	return nil
}

func (p *MesoBagOpened) Deserialize(reader *stream.StreamReader) {
	p.Meso = reader.ReadU32()
}
