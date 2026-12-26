package response

import "github.com/boyism80/fm/stream"

const WebLoginResultMismatch = 17

// WebLoginResult answers a login that came from the web site. A failure is only its number.
type WebLoginResult struct {
	Result uint8
}

func (p *WebLoginResult) Opcode() uint16 {
	return 0x01
}

func (p *WebLoginResult) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(p.Result)
	return nil
}

func (p *WebLoginResult) Deserialize(reader *stream.StreamReader) {
	p.Result = reader.ReadU8()
}
