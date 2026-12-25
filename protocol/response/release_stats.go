package response

import "github.com/boyism80/fm/stream"

type ReleaseStats struct{}

func (p *ReleaseStats) Opcode() uint16 {
	return 0x18
}

func (p *ReleaseStats) Serialize(writer *stream.StreamWriter) error {
	return nil
}

func (p *ReleaseStats) Deserialize(reader *stream.StreamReader) {
}
