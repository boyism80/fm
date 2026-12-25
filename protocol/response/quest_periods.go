package response

import (
	"time"

	"github.com/boyism80/fm/stream"
	"github.com/boyism80/fm/util"
)

type QuestPeriod struct {
	QuestID uint32
	From    time.Time
	To      time.Time
}

type QuestPeriods struct {
	Periods []QuestPeriod
}

func (p *QuestPeriods) Opcode() uint16 {
	return 0x69
}

func (p *QuestPeriods) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(uint8(len(p.Periods)))
	for _, period := range p.Periods {
		writer.WriteU32(period.QuestID)
		writer.WriteU64(util.ToFileTime(period.From))
		writer.WriteU64(util.ToFileTime(period.To))
	}
	return nil
}

func (p *QuestPeriods) Deserialize(reader *stream.StreamReader) {
	p.Periods = make([]QuestPeriod, reader.ReadU8())
	for i := range p.Periods {
		p.Periods[i] = QuestPeriod{
			QuestID: reader.ReadU32(),
			From:    util.FromFileTime(reader.ReadU64()),
			To:      util.FromFileTime(reader.ReadU64()),
		}
	}
}
