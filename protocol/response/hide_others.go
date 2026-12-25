package response

import "github.com/boyism80/fm/stream"

type HideOthers struct {
	Hidden bool
}

func (p *HideOthers) Opcode() uint16 {
	return 0xA6
}

func (p *HideOthers) Serialize(writer *stream.StreamWriter) error {
	writer.WriteBoolean(p.Hidden)
	return nil
}

func (p *HideOthers) Deserialize(reader *stream.StreamReader) {
	p.Hidden = reader.ReadBool()
}
