package bot

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/boyism80/fm/stream"
)

// tape writes every packet a bot sends and receives, one line each: the bot's time in Unix milliseconds, in or out,
// the opcode, and the body in hex. A recorded run gives the packets a server sends a character and what it answers
// the bot's packets with.
type tape struct {
	mu    sync.Mutex
	f     *os.File
	clock func() time.Time
}

func openTape(dir, name string, clock func() time.Time) (*tape, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.Create(filepath.Join(dir, name+".tape"))
	if err != nil {
		return nil, err
	}
	return &tape{f: f, clock: clock}, nil
}

func (t *tape) write(way string, opcode uint16, body []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	_, _ = fmt.Fprintf(t.f, "%d %s %04x %s\n", t.clock().UnixMilli(), way, opcode, hex.EncodeToString(body))
}

// tapedLink is a link whose packets go on a tape.
type tapedLink struct {
	Link
	tape *tape
}

func (l tapedLink) Send(pkt Outbound) error {
	if err := l.Link.Send(pkt); err != nil {
		return err
	}
	w := stream.NewStreamWriter(stream.LittleEndian)
	if err := pkt.Serialize(w); err == nil {
		l.tape.write("out", uint16(pkt.Opcode()), w.Bytes())
	}
	return nil
}

func (l tapedLink) Read() (uint16, []byte, error) {
	opcode, body, err := l.Link.Read()
	if err == nil {
		l.tape.write("in", opcode, body)
	}
	return opcode, body, err
}
