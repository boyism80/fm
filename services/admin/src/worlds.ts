import type { InternalContext } from "@fm/shared/context/internal-context";
import { redisAliveKey } from "@fm/shared/redis-alive-key";
import type { GameServerWorldConfig, InternalConfig } from "@fm/shared/types/internal-config";
import { Refusal } from "./refusal";

export type ChannelState = { id: number; max: number; alive: boolean; online: number };
export type WorldState = { id: number; name: string; channels: ChannelState[]; inCashShops: number };

export class Worlds {
    readonly ids: number[];
    private readonly configs: Record<string, GameServerWorldConfig>;

    constructor(
        private readonly ctx: InternalContext,
        { game_servers, postgresql }: InternalConfig,
    ) {
        this.configs = game_servers.worlds;
        // A world without a database is only a name in the list of the login server.
        this.ids = Object.keys(this.configs)
            .filter((id) => postgresql.worlds[id] !== undefined)
            .map(Number)
            .sort((a, b) => a - b);
    }

    require(worldId: number): number {
        if (!this.ids.includes(worldId)) {
            throw new Refusal("없는 월드입니다.");
        }
        return worldId;
    }

    async state(): Promise<WorldState[]> {
        return Promise.all(
            this.ids.map(async (id) => {
                const { world_name: name, channels, cash_shops: cashShops = [] } = this.configs[String(id)]!;
                const { client } = this.ctx.getRedisGlobalAccess(id);
                const counts = await client.mget([
                    ...channels.map((channel) => redisAliveKey(`w${id}:game:c${channel.channel_id}`)),
                    ...cashShops.map((shop) => redisAliveKey(`w${id}:cashshop:cs${shop.cash_shop_id}`)),
                ]);
                const online = counts.slice(0, channels.length);
                const shopping = counts.slice(channels.length);
                return {
                    id,
                    name,
                    channels: channels.map((channel, index) => ({
                        id: channel.channel_id,
                        max: channel.max_concurrent_users,
                        alive: online[index] != null,
                        online: Number(online[index] ?? 0),
                    })),
                    inCashShops: shopping.reduce((total, count) => total + Number(count ?? 0), 0),
                };
            }),
        );
    }
}
