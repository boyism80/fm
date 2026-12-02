package timers

import (
	"time"

	"github.com/asynkron/protoactor-go/actor"
	"github.com/boyism80/fm/services/game"
)

type MobSpawnTimer struct{}

func (t *MobSpawnTimer) GetName() string {
	return "MobSpawn"
}

// The timer only polls; each map refills on its own MobSpawnInterval (Map.TickMobSpawns).
func (t *MobSpawnTimer) GetInterval() time.Duration {
	return time.Second
}

func (t *MobSpawnTimer) GetInitialDelay() time.Duration {
	return time.Second
}

func (t *MobSpawnTimer) Handle(ctx actor.Context, mapData *game.Map) error {
	if mapData.GetPlayerCount() == 0 {
		return nil
	}

	mapData.TickMobSpawns()

	return nil
}
