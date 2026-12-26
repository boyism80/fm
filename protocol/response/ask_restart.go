package response

import "github.com/boyism80/fm/stream"

// AskRestart tells that the game guard was updated. The client closes itself after the notice when Result is 0.
type AskRestart struct {
	Result uint8
}

func (p *AskRestart) Opcode() uint16 {
	return 0x0E
}

func (p *AskRestart) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(p.Result)
	return nil
}

func (p *AskRestart) Deserialize(reader *stream.StreamReader) {
	p.Result = reader.ReadU8()
}
