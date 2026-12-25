package response

import "github.com/boyism80/fm/stream"

type ShowArenaResult struct{}

func (p *ShowArenaResult) Opcode() uint16 {
	return 0x6C
}

func (p *ShowArenaResult) Serialize(writer *stream.StreamWriter) error {
	return nil
}

func (p *ShowArenaResult) Deserialize(reader *stream.StreamReader) {}
