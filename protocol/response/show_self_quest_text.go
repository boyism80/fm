package response

import "github.com/boyism80/fm/stream"

type ShowSelfQuestText struct {
	Text string
}

func (p *ShowSelfQuestText) Opcode() uint16 {
	return 0x97
}

func (p *ShowSelfQuestText) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(3)
	writer.WriteU8(0)
	writer.WriteStr16(p.Text)
	writer.Write32(noQuestEffect)
	return nil
}

func (p *ShowSelfQuestText) Deserialize(reader *stream.StreamReader) {
	reader.Skip(2)
	p.Text = reader.ReadStr16()
	reader.Skip(4)
}
