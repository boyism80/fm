package response

import "github.com/boyism80/fm/stream"

// The original data has no Effect/Quest.img, and the client fails on an effect it cannot find.
const noQuestEffect int32 = -1

type ShowQuestText struct {
	CharacterID uint32
	Text        string
}

func (p *ShowQuestText) Opcode() uint16 {
	return 0x8F
}

func (p *ShowQuestText) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(p.CharacterID)
	writer.WriteU8(3)
	writer.WriteU8(0)
	writer.WriteStr16(p.Text)
	writer.Write32(noQuestEffect)
	return nil
}

func (p *ShowQuestText) Deserialize(reader *stream.StreamReader) {
	p.CharacterID = reader.ReadU32()
	reader.Skip(2)
	p.Text = reader.ReadStr16()
	reader.Skip(4)
}
