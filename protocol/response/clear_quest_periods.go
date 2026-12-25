package response

import "github.com/boyism80/fm/stream"

type ClearQuestPeriods struct {
}

func (p *ClearQuestPeriods) Opcode() uint16 {
	return 0x68
}

func (p *ClearQuestPeriods) Serialize(writer *stream.StreamWriter) error {
	return nil
}

func (p *ClearQuestPeriods) Deserialize(reader *stream.StreamReader) {
}
