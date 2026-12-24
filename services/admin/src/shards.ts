import type { Pool } from "pg";
import type { InternalContext } from "@fm/shared/context/internal-context";

export const PAGE_SIZE = 25;

export type Shard = { pool: Pool; worldIds: number[] };
export type Page<Row> = { total: number; page: number; size: number; rows: Row[] };

const databaseOf = ({ options }: Pool) => `${options.host}:${options.port}/${options.database}`;

/** Every database that the pools of the worlds lead to once, as shards and worlds may share one. */
function distinct(worldIds: number[], poolsOf: (worldId: number) => Pool[]): Shard[] {
    const shards = new Map<string, Shard>();
    for (const worldId of worldIds) {
        for (const pool of poolsOf(worldId)) {
            const shard = shards.get(databaseOf(pool)) ?? { pool, worldIds: [] };
            shards.set(databaseOf(pool), shard);
            if (!shard.worldIds.includes(worldId)) {
                shard.worldIds.push(worldId);
            }
        }
    }
    return [...shards.values()];
}

export const dataShards = (ctx: InternalContext, worldIds: number[]) =>
    distinct(worldIds, (worldId) => ctx.getPgDataPools(worldId));
export const globalShards = (ctx: InternalContext, worldIds: number[]) =>
    distinct(worldIds, (worldId) => [ctx.getPgGlobalPool(worldId)]);

/** One page of a list spread over databases: each gives its first rows up to that page, and the page is cut from them in order. */
export async function pageOf<Row>(
    shards: Shard[],
    page: number,
    compare: (a: Row, b: Row) => number,
    read: (shard: Shard, limit: number) => Promise<{ total: number; rows: Row[] }>,
): Promise<Page<Row>> {
    const parts = await Promise.all(shards.map((shard) => read(shard, page * PAGE_SIZE)));
    const rows = parts.flatMap((part) => part.rows).sort(compare);
    return {
        total: parts.reduce((total, part) => total + part.total, 0),
        page,
        size: PAGE_SIZE,
        rows: rows.slice((page - 1) * PAGE_SIZE, page * PAGE_SIZE),
    };
}
