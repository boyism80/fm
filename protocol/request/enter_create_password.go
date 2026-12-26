package request

import "github.com/boyism80/fm/stream"

type EnterCreatePassword struct {
	Password string
}

func (*EnterCreatePassword) Opcode() byte { return 0xC1 }

func (r *EnterCreatePassword) Serialize(writer *stream.StreamWriter) error {
	writer.WriteStr16(r.Password)
	return nil
}

func (r *EnterCreatePassword) Deserialize(reader *stream.StreamReader) {
	r.Password = reader.ReadStr16()
}
