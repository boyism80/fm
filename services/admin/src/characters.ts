import type { InternalContext } from "@fm/shared/context/internal-context";
import type { SessionRepository } from "@fm/shared/repos/session-repository";
import { AccountSessionState } from "@fm/shared/session-state";
import type { AccountSession } from "@fm/shared/session-types";
import type { GameData } from "./game-data";
import { lookOf, type Look, type Worn } from "./look";
import { dataShards, pageOf, type Page } from "./shards";

const MAX_INT = 2_147_483_647;

export type CharacterRow = {
    id: number;
    account_id: number;
    world_id: number;
    name: string;
    gender: number;
    skin_color: number;
    face: number;
    hair: number;
    level: number;
    class_id: number;
    exp: number;
    map_id: number;
    meso: number;
    population: number;
    saved_at: Date | null;
    created_at: Date;
    str: number;
    dex: number;
    int_stat: number;
    luk: number;
    hp: number;
    max_hp: number;
    mp: number;
    max_mp: number;
    ability_point: number;
    skill_point: number;
    slot_limits: number[] | null;
};

export type Person = {
    id: number;
    name: string;
    worldId: number;
    accountId: number;
    loginId: string;
    level: number;
    classId: number;
    map: string;
    /** The channel it plays in, "cashshop", or null while it is offline. */
    place: number | "cashshop" | null;
    meso: number;
    fame: number;
    guildId: number | null;
    guild: string;
    banReason: string | null;
    banned: boolean;
    mutedUntil: Date | null;
    savedAt: Date | null;
    gender: number;
    look: Look;
};

export type PeopleFilter = {
    worldIds: number[];
    text: string;
    state: "" | "online" | "blocked";
    channelId: number | null;
    minLevel: number;
    maxLevel: number;
    page: number;
};

type AccountRow = {
    id: number;
    login_id: string;
    is_banned: boolean;
    ban_reason: string | null;
    chat_blocked_until: Date | null;
};

export const containing = (text: string) => `%${text.replace(/[\\%_]/g, "\\$&")}%`;

function placeOf(session: AccountSession | null | undefined, characterId: number): Person["place"] {
    if (session == null || session.characterId !== characterId) {
        return null;
    }
    if (session.state === AccountSessionState.ACCOUNT_SESSION_STATE_CASH_SHOP) {
        return "cashshop";
    }
    return session.state === AccountSessionState.ACCOUNT_SESSION_STATE_GAME ? session.channelId : null;
}

/** Finds characters of all worlds, with what belongs to them in the other databases. */
export class Characters {
    constructor(
        private readonly ctx: InternalContext,
        private readonly sessions: SessionRepository,
        private readonly gameData: GameData,
        private readonly worldIds: number[],
    ) {}

    async findPage(filter: PeopleFilter): Promise<Page<Person>> {
        const unified = this.ctx.getPgUnifiedPool();
        const number = Number(filter.text);
        const owner = await unified.query("SELECT id FROM accounts WHERE login_id = $1", [filter.text]);
        const online = filter.state === "online" || filter.channelId != null ? await this.onlineIds(filter) : null;
        const blocked =
            filter.state === "blocked"
                ? await unified.query("SELECT id FROM accounts WHERE is_banned OR chat_blocked_until > NOW()")
                : null;
        const found = await pageOf<CharacterRow>(
            dataShards(this.ctx, filter.worldIds),
            filter.page,
            (a, b) => b.level - a.level || b.exp - a.exp || a.id - b.id,
            async ({ pool, worldIds }, limit) => {
                const where = `FROM characters WHERE NOT deleted AND world_id = ANY($1::int[]) AND level BETWEEN $2 AND $3
                    AND ($4 = '' OR name ILIKE $5 OR id = $6 OR account_id = $7)
                    AND ($8::int[] IS NULL OR id = ANY($8)) AND ($9::int[] IS NULL OR account_id = ANY($9))`;
                const values = [
                    worldIds,
                    filter.minLevel,
                    filter.maxLevel,
                    filter.text,
                    containing(filter.text),
                    Number.isInteger(number) && number > 0 && number <= MAX_INT ? number : null,
                    owner.rows[0]?.id ?? null,
                    online,
                    blocked?.rows.map((row) => row.id) ?? null,
                ];
                const [count, rows] = await Promise.all([
                    pool.query(`SELECT COUNT(*)::int AS total ${where}`, values),
                    pool.query(`SELECT * ${where} ORDER BY level DESC, exp DESC, id LIMIT ${limit}`, values),
                ]);
                return { total: count.rows[0].total, rows: rows.rows };
            },
        );
        return { ...found, rows: await this.describe(found.rows) };
    }

    async row(characterId: number): Promise<CharacterRow | null> {
        return (await this.rows("id = $1", [characterId]))[0] ?? null;
    }

    /** In the order of the ids. Characters that are gone are left out. */
    async byIds(ids: number[]): Promise<Person[]> {
        const people = new Map(
            (await this.describe(await this.rows("id = ANY($1::int[])", [ids]))).map((one) => [one.id, one]),
        );
        return ids.flatMap((id) => people.get(id) ?? []);
    }

    async byNames(names: string[]): Promise<Person[]> {
        const found = await this.ctx
            .getPgUnifiedPool()
            .query(
                "SELECT character_id FROM character_name_registry WHERE LOWER(name) = ANY($1) AND reserved_at IS NULL",
                [names.map((name) => name.toLowerCase())],
            );
        return this.byIds(found.rows.map((row) => row.character_id));
    }

    async ofAccount(accountId: number): Promise<Person[]> {
        return this.describe(await this.rows("account_id = $1", [accountId]));
    }

    async worn(worldId: number, characterIds: number[]): Promise<Map<number, Worn[]>> {
        const worn = new Map<number, Worn[]>();
        for (const { pool } of dataShards(this.ctx, [worldId])) {
            const { rows } = await pool.query(
                "SELECT owner_id, slot, item_id FROM inventory WHERE owner_id = ANY($1::int[]) AND slot < 0",
                [characterIds],
            );
            for (const row of rows) {
                worn.set(row.owner_id, [...(worn.get(row.owner_id) ?? []), { slot: row.slot, itemId: row.item_id }]);
            }
        }
        return worn;
    }

    async describe(rows: CharacterRow[]): Promise<Person[]> {
        if (rows.length === 0) {
            return [];
        }
        const accountIds = [...new Set(rows.map((row) => row.account_id))];
        const worldIds = [...new Set(rows.map((row) => row.world_id))];
        const idsIn = (worldId: number) => rows.filter((row) => row.world_id === worldId).map((row) => row.id);
        const [accounts, sessions, guilds, worn] = await Promise.all([
            this.ctx
                .getPgUnifiedPool()
                .query(
                    "SELECT id, login_id, is_banned, ban_reason, chat_blocked_until FROM accounts WHERE id = ANY($1::int[])",
                    [accountIds],
                ),
            Promise.all(accountIds.map((id) => this.sessions.getAccountSession(id))),
            this.guildsOf(
                worldIds,
                rows.map((row) => row.id),
            ),
            Promise.all(worldIds.map((worldId) => this.worn(worldId, idsIn(worldId)))),
        ]);
        const accountById = new Map((accounts.rows as AccountRow[]).map((row) => [row.id, row]));
        const sessionById = new Map(accountIds.map((id, index) => [id, sessions[index]]));
        const wornById = new Map(worn.flatMap((one) => [...one]));
        return rows.map((row) => {
            const account = accountById.get(row.account_id);
            const guild = guilds.get(row.id);
            const muted = account?.chat_blocked_until ?? null;
            return {
                id: row.id,
                name: row.name,
                worldId: row.world_id,
                accountId: row.account_id,
                loginId: account?.login_id ?? "",
                level: row.level,
                classId: row.class_id,
                map: this.gameData.mapName(row.map_id),
                place: placeOf(sessionById.get(row.account_id), row.id),
                meso: row.meso,
                fame: row.population,
                guildId: guild?.id ?? null,
                guild: guild?.name ?? "",
                banned: account?.is_banned ?? false,
                banReason: account?.ban_reason ?? null,
                mutedUntil: muted != null && muted.getTime() > Date.now() ? muted : null,
                savedAt: row.saved_at,
                gender: row.gender,
                look: lookOf(
                    { gender: row.gender, skin: row.skin_color, face: row.face, hair: row.hair },
                    wornById.get(row.id) ?? [],
                ),
            };
        });
    }

    private async rows(condition: string, values: unknown[]): Promise<CharacterRow[]> {
        const parts = await Promise.all(
            dataShards(this.ctx, this.worldIds).map(({ pool }) =>
                pool.query(
                    `SELECT * FROM characters WHERE NOT deleted AND ${condition} ORDER BY world_id, level DESC, id`,
                    values,
                ),
            ),
        );
        return parts.flatMap((part) => part.rows as CharacterRow[]);
    }

    private async onlineIds({ worldIds, channelId }: PeopleFilter): Promise<number[]> {
        return (await this.sessions.listAccountSessions()).flatMap((session) => {
            const { characterId, worldId } = session;
            if (characterId == null || worldId == null || !worldIds.includes(worldId)) {
                return [];
            }
            const place = placeOf(session, characterId);
            return place != null && (channelId == null || place === channelId) ? [characterId] : [];
        });
    }

    private async guildsOf(
        worldIds: number[],
        characterIds: number[],
    ): Promise<Map<number, { id: number; name: string }>> {
        const members = new Map<number, number>();
        for (const { pool } of dataShards(this.ctx, worldIds)) {
            const { rows } = await pool.query(
                "SELECT character_id, guild_id FROM guild_members WHERE character_id = ANY($1::int[])",
                [characterIds],
            );
            for (const row of rows) {
                members.set(row.character_id, Number(row.guild_id));
            }
        }
        const names = await this.ctx
            .getPgUnifiedPool()
            .query("SELECT guild_id, name FROM guild_name_registry WHERE guild_id = ANY($1::bigint[])", [
                [...new Set(members.values())],
            ]);
        const nameById = new Map(names.rows.map((row) => [Number(row.guild_id), row.name as string]));
        return new Map([...members].map(([characterId, id]) => [characterId, { id, name: nameById.get(id) ?? "" }]));
    }
}
