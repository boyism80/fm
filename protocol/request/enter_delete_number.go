package request

import (
	"fmt"

	"github.com/boyism80/fm/stream"
)

type EnterDeleteNumber struct {
	Number uint32
}

func (*EnterDeleteNumber) Opcode() byte { return 0x12 }

func (r *EnterDeleteNumber) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(r.Number)
	return nil
}

func (r *EnterDeleteNumber) Deserialize(reader *stream.StreamReader) {
	r.Number = reader.ReadU32()
}

func (r *EnterDeleteNumber) String() string {
	return fmt.Sprintf("EnterDeleteNumber{Number:%d}", r.Number)
}
