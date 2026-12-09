package load

import (
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/common/config"
	"github.com/boyism80/fm/maple/wz"
)

// outfitWait is how long a made character stays on after its setup finished, for the server to answer the last of its
// packets (the scrolls it read) before the bot leaves and the server saves it.
const outfitWait = 2 * time.Second

// Outfit makes the character of every load profile as a load bot makes it (prepare) and leaves it on the map of the
// profile without playing. Each lives on the account its class and level name (bot_<class>x<level>_1, character
// b<class>x<level>1), so a player logs in to the one the bot of that class and level hunts with.
func Outfit(cfg *config.Bot, resources *wz.Resources, brain *Brain) error {
	var errs []error
	for _, p := range cfg.Load.Profiles {
		if err := outfitProfile(cfg, resources, brain, p); err != nil {
			errs = append(errs, fmt.Errorf("class %d level %d: %w", p.Class, p.Level, err))
		}
	}
	return errors.Join(errs...)
}

func outfitProfile(cfg *config.Bot, resources *wz.Resources, brain *Brain, p config.BotProfile) error {
	if p.Channel != nil {
		own := *cfg
		own.Channel = *p.Channel
		cfg = &own
	}
	b, err := bot.New(cfg, fmt.Sprintf("%dx%d", p.Class, p.Level), 1)
	if err != nil {
		return err
	}
	if err := b.Enter(); err != nil {
		return err
	}
	defer b.Close()

	packets := make(chan *packetReceived, 256)
	closed := make(chan error, 1)
	b.Listen(func(gen int, opcode uint16, body []byte) {
		packets <- &packetReceived{gen: gen, opcode: opcode, body: body}
	}, func(gen int, err error) {
		closed <- err
	})
	a := NewBotActor(b, resources, p, 0, nil, brain, NewMetrics(), nil, nil, newRoster("", ""), nil)
	a.prepare()

	timeout := time.After(time.Minute)
	var leave <-chan time.Time
	for {
		select {
		case msg := <-packets:
			a.receive(msg)
			if a.ready && leave == nil {
				leave = time.After(outfitWait)
			}
		case <-leave:
			log.Printf("outfit: account %s character %s is class %d level %d on map %d channel %d", b.ID, b.Name, p.Class, p.Level, p.Map, cfg.Channel)
			return nil
		case err := <-closed:
			return fmt.Errorf("disconnected: %w", err)
		case <-timeout:
			return fmt.Errorf("setup did not finish in a minute")
		}
	}
}
