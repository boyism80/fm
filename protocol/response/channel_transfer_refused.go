package response

import "github.com/boyism80/fm/stream"

type ChannelTransferRefused struct{}

func (*ChannelTransferRefused) Opcode() uint16 { return 0x5E }

func (*ChannelTransferRefused) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(0)
	return nil
}

func (*ChannelTransferRefused) Deserialize(reader *stream.StreamReader) {
	reader.Skip(1)
}
