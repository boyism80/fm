package response

import "github.com/boyism80/fm/stream"

type ShowRewardRoulette struct {
	Rings [3]uint32
}

func (p *ShowRewardRoulette) Opcode() uint16 {
	return 0x5F
}

func (p *ShowRewardRoulette) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(uint8(EnvironmentChangeModeRoulette))
	for _, stop := range p.Rings {
		writer.WriteU32(stop)
	}
	return nil
}

func (p *ShowRewardRoulette) Deserialize(reader *stream.StreamReader) {
	reader.ReadU8()
	for i := range p.Rings {
		p.Rings[i] = reader.ReadU32()
	}
}
