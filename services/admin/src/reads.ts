import type { InternalContext } from "@fm/shared/context/internal-context";
import {
    CashCouponKind,
    CashItem,
    Inventory,
    RankingKind,
    type RankingEntry,
} from "@fm/shared/protobuf/generated/fminternal/internal_service";
import type { CashShopRepository } from "@fm/shared/repos/cash-shop-repository";
import { ClaimVerdict, type ClaimedRow, type ClaimRepository } from "@fm/shared/repos/claim-repository";
import type { ParcelRepository } from "@fm/shared/repos/parcel-repository";
import type { PlayerNpcRepository } from "@fm/shared/repos/player-npc-repository";
import type { AccountModel } from "@fm/shared/types/repository-models";
import { containing, type Characters } from "./characters";
import type { GameData } from "./game-data";
import type { Internal } from "./internal";
import { lookOf } from "./look";
import { Refusal } from "./refusal";
import { dataShards, globalShards, pageOf } from "./shards";
import type { UniqueIds } from "./unique-id";
import type { Worlds } from "./worlds";
import { ROLE_ADMIN } from "./operators";

const MAX_NAMES = 100;
const MAX_CLAIMS = 100;
const QUEST_STARTED = 1;
const CLAIM_VERDICTS: Record<string, ClaimVerdict> = {
    "": ClaimVerdict.WAITING,
    done: ClaimVerdict.DONE,
    false: ClaimVerdict.FALSE,
};

type GuildRow = {
    guild_id: string;
    world_id: number;
    name: string;
    leader_character_id: number;
    gp: number;
    weekly_gp: number;
    capacity: number;
    notice: string;
    alliance_id: string | null;
    members: number;
};
type CouponRow = { code: string; kind: number; value: number; used_by: number | null; created_at: Date; world: number };
type FailureRow = {
    id: string;
    world_id: number;
    operation: string;
    subject: string;
    error_code: string;
    error_message: string;
    created_at: Date;
};

export class Reads {
    constructor(
        private readonly ctx: InternalContext,
        private readonly worlds: Worlds,
        private readonly characters: Characters,
        private readonly gameData: GameData,
        private readonly internal: Internal,
        private readonly uniqueIds: UniqueIds,
        private readonly cashShop: CashShopRepository,
        private readonly parcels: ParcelRepository,
        private readonly playerNpcs: PlayerNpcRepository,
        private readonly claims: ClaimRepository,
    ) {}

    state() {
        return this.worlds.state();
    }

    async summary(params: URLSearchParams) {
        const worldIds = this.scope(params);
        const failures = await Promise.all(
            globalShards(this.ctx, worldIds).map((shard) =>
                shard.pool.query(
                    `SELECT COUNT(*)::int AS total, MAX(created_at) AS last FROM db_failures
                     WHERE world_id = ANY($1::int[]) AND created_at > NOW() - INTERVAL '24 hours'`,
                    [shard.worldIds],
                ),
            ),
        );
        const blocked = await this.ctx
            .getPgUnifiedPool()
            .query("SELECT COUNT(*)::int AS total FROM accounts WHERE is_banned OR chat_blocked_until > NOW()");
        const lasts = failures.flatMap(({ rows }) => (rows[0].last == null ? [] : [rows[0].last as Date]));
        return {
            failures: failures.reduce((total, { rows }) => total + Number(rows[0].total), 0),
            lastFailure: lasts.sort((a, b) => b.getTime() - a.getTime())[0] ?? null,
            blocked: blocked.rows[0].total as number,
            claims: await this.claims.countWaiting(worldIds),
        };
    }

    users(params: URLSearchParams) {
        const [low = 0, high = 999] = (params.get("level") || "0-999").split("-").map(Number);
        const channel = params.get("channel") ?? "";
        const state = params.get("state") ?? "";
        return this.characters.findPage({
            worldIds: this.scope(params),
            text: (params.get("q") ?? "").trim(),
            state: state === "online" || state === "blocked" ? state : "",
            channelId: channel === "" ? null : Number(channel),
            minLevel: Number.isInteger(low) ? low : 0,
            maxLevel: Number.isInteger(high) ? high : 999,
            page: this.page(params),
        });
    }

    async people(params: URLSearchParams) {
        const names = [...new Set((params.get("names") ?? "").split(",").filter((name) => name !== ""))];
        if (names.length > MAX_NAMES) {
            throw new Refusal(`한 번에 ${MAX_NAMES}명까지 지급할 수 있습니다.`);
        }
        const people = await this.characters.byNames(names);
        return people.map((one) => ({ ...one, requestId: this.uniqueIds.next(one.worldId) }));
    }

    async user(params: URLSearchParams) {
        const row = await this.character(params);
        const [person] = await this.characters.describe([row]);
        return {
            ...person,
            stats: {
                str: row.str,
                dex: row.dex,
                int: row.int_stat,
                luk: row.luk,
                hp: row.hp,
                maxHp: row.max_hp,
                mp: row.mp,
                maxMp: row.max_mp,
                exp: row.exp,
                ap: row.ability_point,
                sp: row.skill_point,
            },
        };
    }

    async userItems(params: URLSearchParams) {
        const row = await this.character(params);
        const { rows } = await this.ctx
            .getPgDataPool(row.world_id, row.id)
            .query(
                "SELECT inventory_type, slot, item_id, count FROM inventory WHERE owner_id = $1 ORDER BY inventory_type, slot",
                [row.id],
            );
        return {
            slotLimits: row.slot_limits ?? [],
            items: rows.map((item) => ({
                type: item.inventory_type as number,
                slot: item.slot as number,
                itemId: item.item_id as number,
                name: this.gameData.itemName(item.item_id),
                count: item.count as number,
            })),
        };
    }

    async userGrowth(params: URLSearchParams) {
        const row = await this.character(params);
        const pool = this.ctx.getPgDataPool(row.world_id, row.id);
        const [skills, quests] = await Promise.all([
            pool.query(
                "SELECT skill_id, level, master_level FROM character_skills WHERE character_id = $1 AND level > 0 ORDER BY skill_id DESC",
                [row.id],
            ),
            pool.query(
                "SELECT quest_id, status FROM character_quests WHERE character_id = $1 AND status > 0 ORDER BY status, updated_at DESC",
                [row.id],
            ),
        ]);
        return {
            skills: skills.rows.map((skill) => ({
                name: this.gameData.skillName(Number(skill.skill_id)),
                level: skill.level as number,
                master: skill.master_level as number,
            })),
            quests: quests.rows.map((quest) => ({
                name: this.gameData.questName(quest.quest_id),
                started: quest.status === QUEST_STARTED,
            })),
        };
    }

    async userSocial(params: URLSearchParams) {
        const row = await this.character(params);
        const pool = this.ctx.getPgDataPool(row.world_id, row.id);
        const global = this.ctx.getPgGlobalPool(row.world_id);
        const [buddies, state, marriage, family] = await Promise.all([
            pool.query("SELECT buddy_character_id FROM character_buddies WHERE character_id = $1 AND NOT pending", [
                row.id,
            ]),
            pool.query("SELECT party_id, buddy_capacity FROM character_realtime_state WHERE character_id = $1", [
                row.id,
            ]),
            global.query(
                "SELECT groom_id, groom_name, bride_name FROM marriages WHERE NOT ended AND (groom_id = $1 OR bride_id = $1)",
                [row.id],
            ),
            global.query("SELECT COUNT(*)::int AS juniors FROM social_family WHERE senior_id = $1", [row.id]),
        ]);
        const couple = marriage.rows[0];
        return {
            buddies: await this.characters.byIds(buddies.rows.map((buddy) => buddy.buddy_character_id)),
            buddyCapacity: (state.rows[0]?.buddy_capacity ?? null) as number | null,
            inParty: state.rows[0]?.party_id != null,
            partner:
                couple === undefined
                    ? null
                    : ((couple.groom_id === row.id ? couple.bride_name : couple.groom_name) as string),
            juniors: family.rows[0].juniors as number,
        };
    }

    async userCash(params: URLSearchParams) {
        const row = await this.character(params);
        const [balance, items, parcels] = await Promise.all([
            this.cashShop.findBalance(row.account_id),
            this.cashShop.findItems(row.world_id, row.account_id),
            this.parcels.findByReceiver(row.world_id, row.id),
        ]);
        const named = (item: Inventory | undefined) =>
            item === undefined ? null : { name: this.gameData.itemName(item.itemId), count: item.count };
        return {
            ...balance,
            items: items.map(({ item }) => named(CashItem.fromJSON(item).item)),
            parcels: parcels.map((parcel) => ({
                sender: parcel.sender_name,
                meso: parcel.meso,
                message: parcel.message,
                sentAt: parcel.sent_at,
                item: parcel.item == null ? null : named(Inventory.fromJSON(parcel.item)),
            })),
        };
    }

    async userAccount(params: URLSearchParams) {
        const row = await this.character(params);
        const unified = this.ctx.getPgUnifiedPool();
        const [account, worlds, characters] = await Promise.all([
            unified.query(
                "SELECT id, login_id, role, second_password_hash IS NOT NULL AS locked, created_at FROM accounts WHERE id = $1",
                [row.account_id],
            ),
            unified.query("SELECT character_slot_count FROM account_worlds WHERE account_id = $1 AND world_id = $2", [
                row.account_id,
                row.world_id,
            ]),
            this.characters.ofAccount(row.account_id),
        ]);
        const found = account.rows[0];
        return {
            id: found.id as number,
            loginId: found.login_id as string,
            isAdmin: found.role === ROLE_ADMIN,
            hasSecondPassword: found.locked as boolean,
            createdAt: found.created_at as Date,
            slots: (worlds.rows[0]?.character_slot_count ?? null) as number | null,
            characters,
        };
    }

    async guilds(params: URLSearchParams) {
        const text = (params.get("q") ?? "").trim();
        const found = await pageOf<GuildRow>(
            dataShards(this.ctx, this.scope(params)),
            this.page(params),
            (a, b) => b.gp - a.gp || Number(a.guild_id) - Number(b.guild_id),
            async ({ pool, worldIds }, limit) => {
                const where =
                    "FROM guilds WHERE disbanded_at IS NULL AND world_id = ANY($1::int[]) AND ($2 = '' OR name ILIKE $3)";
                const values = [worldIds, text, containing(text)];
                const [count, rows] = await Promise.all([
                    pool.query(`SELECT COUNT(*)::int AS total ${where}`, values),
                    pool.query(
                        `SELECT *, (SELECT COUNT(*)::int FROM guild_members WHERE guild_members.guild_id = guilds.guild_id) AS members
                         ${where} ORDER BY gp DESC, guild_id LIMIT ${limit}`,
                        values,
                    ),
                ]);
                return { total: count.rows[0].total, rows: rows.rows };
            },
        );
        const leaders = await this.namesOf(found.rows.map((row) => row.leader_character_id));
        return { ...found, rows: found.rows.map((row) => this.guildOf(row, leaders)) };
    }

    async guild(params: URLSearchParams) {
        const guildId = this.number(params, "id");
        for (const { pool } of dataShards(this.ctx, this.worlds.ids)) {
            const { rows } = await pool.query("SELECT * FROM guilds WHERE guild_id = $1 AND disbanded_at IS NULL", [
                guildId,
            ]);
            const row = rows[0] as GuildRow | undefined;
            if (row === undefined) {
                continue;
            }
            const members = await pool.query(
                "SELECT character_id FROM guild_members WHERE guild_id = $1 ORDER BY guild_rank, joined_at",
                [guildId],
            );
            const alliance = await this.ctx
                .getPgUnifiedPool()
                .query("SELECT name FROM alliance_name_registry WHERE alliance_id = $1 AND world_id = $2", [
                    row.alliance_id,
                    row.world_id,
                ]);
            const leaders = await this.namesOf([row.leader_character_id]);
            return {
                ...this.guildOf({ ...row, members: members.rows.length }, leaders),
                alliance: (alliance.rows[0]?.name ?? "") as string,
                people: await this.characters.byIds(members.rows.map((member) => member.character_id)),
            };
        }
        throw new Refusal("없는 길드입니다.", 404);
    }

    async ranking(params: URLSearchParams) {
        const worldId = this.world(params);
        const top = async (kind: RankingKind, count: number) =>
            (await this.internal.call(this.internal.client.getRanking, { kind, worldId, count })).entries;
        const [overall, fame, guild] = await Promise.all([
            top(RankingKind.RANKING_KIND_OVERALL, 10),
            top(RankingKind.RANKING_KIND_FAME, 5),
            top(RankingKind.RANKING_KIND_GUILD, 5),
        ]);
        const people = new Map(
            (await this.characters.byIds([...overall, ...fame].map((entry) => entry.subjectId))).map((one) => [
                one.id,
                one,
            ]),
        );
        const ranked = (entries: RankingEntry[]) =>
            entries.map((entry) => ({ ...entry, person: people.get(entry.subjectId) ?? null }));
        return { overall: ranked(overall), fame: ranked(fame), guild };
    }

    async items(params: URLSearchParams) {
        return this.gameData.findItems(params.get("q") ?? "");
    }

    async commodities(params: URLSearchParams) {
        return this.gameData.findCommodities(params.get("q") ?? "");
    }

    async shops(params: URLSearchParams) {
        const worldId = this.world(params);
        const itemId = this.number(params, "item");
        const { entries } = await this.internal.call(this.internal.client.searchShops, {
            worldId,
            itemId,
            highFirst: params.get("sort") === "high",
        });
        return {
            item: this.gameData.itemName(itemId),
            rows: entries.map((entry) => ({
                owner: entry.ownerName,
                channelId: entry.channelId,
                map: this.gameData.mapName(entry.mapId),
                title: entry.title,
                perBundle: entry.perBundle,
                bundles: entry.bundles,
                price: entry.price,
            })),
        };
    }

    async coupons(params: URLSearchParams) {
        const used = params.get("used") ?? "";
        const code = (params.get("code") ?? "").trim();
        const found = await pageOf<CouponRow>(
            globalShards(this.ctx, this.scope(params)),
            this.page(params),
            (a, b) => b.created_at.getTime() - a.created_at.getTime() || a.code.localeCompare(b.code),
            async ({ pool, worldIds }, limit) => {
                const where = `FROM cash_coupons WHERE ($1 = '' OR code ILIKE $2)
                    AND ($3 = '' OR (used_at IS NOT NULL) = ($3 = 'yes'))`;
                const values = [code, containing(code), used];
                const [count, rows] = await Promise.all([
                    pool.query(`SELECT COUNT(*)::int AS total ${where}`, values),
                    pool.query(
                        `SELECT code, kind, value, used_by, created_at ${where} ORDER BY created_at DESC, code LIMIT ${limit}`,
                        values,
                    ),
                ]);
                return { total: count.rows[0].total, rows: rows.rows.map((row) => ({ ...row, world: worldIds[0] })) };
            },
        );
        const accounts = await this.ctx
            .getPgUnifiedPool()
            .query("SELECT id, login_id FROM accounts WHERE id = ANY($1::int[])", [
                found.rows.flatMap((row) => row.used_by ?? []),
            ]);
        const loginIds = new Map(accounts.rows.map((row) => [row.id, row.login_id as string]));
        return {
            ...found,
            rows: found.rows.map((row) => ({
                code: row.code,
                worldId: row.world,
                kind: row.kind,
                value: row.value,
                item:
                    row.kind === CashCouponKind.CASH_COUPON_KIND_ITEM
                        ? (this.gameData.commodity(row.value)?.name ?? `상품 ${row.value}`)
                        : null,
                usedBy: row.used_by == null ? null : (loginIds.get(row.used_by) ?? `계정 ${row.used_by}`),
                createdAt: row.created_at,
            })),
        };
    }

    async npcs(params: URLSearchParams) {
        const rows = await this.playerNpcs.list(this.world(params));
        return rows.map((row) => ({
            npcId: row.npc_id,
            characterId: row.character_id,
            name: row.name,
            map: this.gameData.mapName(row.map_id),
            look: lookOf(
                row,
                row.equips.map((equip) => ({ slot: equip.slot, itemId: equip.item_id })),
            ),
        }));
    }

    async claimed(params: URLSearchParams) {
        const kind = params.get("kind") ?? "";
        const filter = {
            worldIds: this.scope(params),
            verdict: CLAIM_VERDICTS[params.get("verdict") ?? ""] ?? ClaimVerdict.WAITING,
            kind: kind === "" ? null : this.number(params, "kind"),
            name: containing((params.get("q") ?? "").trim()),
        };
        return pageOf<ClaimedRow>(
            [{ pool: this.ctx.getPgUnifiedPool(), worldIds: filter.worldIds }],
            this.page(params),
            (a, b) => b.last.getTime() - a.last.getTime() || a.target_character_id - b.target_character_id,
            (_shard, limit) => this.claims.listTargets(filter, limit),
        );
    }

    async claimsAgainst(params: URLSearchParams) {
        const targetId = this.number(params, "id");
        const claims = await this.claims.listAgainst(targetId, MAX_CLAIMS);
        const latest = claims[0];
        if (latest === undefined) {
            throw new Refusal("신고된 적이 없는 캐릭터입니다.", 404);
        }
        const [person] = await this.characters.byIds([targetId]);
        const judges = await this.loginIds(claims.flatMap((claim) => claim.judged_by ?? []));
        return {
            id: targetId,
            name: latest.target_name,
            person: person ?? null,
            claims: claims.map((claim) => ({
                id: claim.id,
                claimantId: claim.claimant_character_id,
                claimant: claim.claimant_name,
                kind: claim.kind,
                description: claim.description,
                chatLog: claim.chat_log,
                channelId: claim.channel_id,
                map: this.gameData.mapName(claim.map_id),
                filedAt: claim.created_at,
                verdict: claim.verdict,
                judgedBy: claim.judged_by == null ? "" : (judges.get(claim.judged_by) ?? ""),
                judgedAt: claim.judged_at,
            })),
        };
    }

    failures(params: URLSearchParams) {
        return pageOf<FailureRow>(
            globalShards(this.ctx, this.scope(params)),
            this.page(params),
            (a, b) => b.created_at.getTime() - a.created_at.getTime(),
            async ({ pool, worldIds }, limit) => {
                const [count, rows] = await Promise.all([
                    pool.query("SELECT COUNT(*)::int AS total FROM db_failures WHERE world_id = ANY($1::int[])", [
                        worldIds,
                    ]),
                    pool.query(
                        `SELECT id, world_id, operation, subject, error_code, error_message, created_at FROM db_failures
                         WHERE world_id = ANY($1::int[]) ORDER BY created_at DESC LIMIT ${limit}`,
                        [worldIds],
                    ),
                ]);
                return { total: count.rows[0].total, rows: rows.rows };
            },
        );
    }

    async operators(params: URLSearchParams) {
        const text = (params.get("q") ?? "").trim();
        const found = await pageOf<{
            id: number;
            login_id: string;
            main_character_id: number | null;
            created_at: Date;
        }>(
            [{ pool: this.ctx.getPgUnifiedPool(), worldIds: [] }],
            this.page(params),
            (a, b) => a.id - b.id,
            async ({ pool }, limit) => {
                const where = "FROM accounts WHERE role = $1 AND NOT is_banned AND ($2 = '' OR login_id ILIKE $3)";
                const values = [ROLE_ADMIN, text, containing(text)];
                const [count, rows] = await Promise.all([
                    pool.query(`SELECT COUNT(*)::int AS total ${where}`, values),
                    pool.query(
                        `SELECT id, login_id, main_character_id, created_at ${where} ORDER BY id LIMIT ${limit}`,
                        values,
                    ),
                ]);
                return { total: count.rows[0].total, rows: rows.rows };
            },
        );
        const mains = await this.characters.byIds(found.rows.flatMap((row) => row.main_character_id ?? []));
        return {
            ...found,
            rows: found.rows.map((row) => ({
                accountId: row.id,
                loginId: row.login_id,
                createdAt: row.created_at,
                main: mains.find((one) => one.id === row.main_character_id) ?? null,
            })),
        };
    }

    async mine({ accountId, mainCharacterId }: AccountModel) {
        const characters = await this.characters.ofAccount(accountId);
        return { characters, main: characters.find((one) => one.id === mainCharacterId) ?? null };
    }

    private guildOf(row: GuildRow, leaders: Map<number, string>) {
        return {
            id: Number(row.guild_id),
            worldId: row.world_id,
            name: row.name,
            leader: leaders.get(row.leader_character_id) ?? "",
            members: row.members,
            capacity: row.capacity,
            gp: row.gp,
            weeklyGp: row.weekly_gp,
            notice: row.notice,
        };
    }

    private async namesOf(characterIds: number[]): Promise<Map<number, string>> {
        const { rows } = await this.ctx
            .getPgUnifiedPool()
            .query("SELECT character_id, name FROM character_name_registry WHERE character_id = ANY($1::int[])", [
                characterIds,
            ]);
        return new Map(rows.map((row) => [row.character_id, row.name]));
    }

    private async loginIds(accountIds: number[]): Promise<Map<number, string>> {
        const { rows } = await this.ctx
            .getPgUnifiedPool()
            .query("SELECT id, login_id FROM accounts WHERE id = ANY($1::int[])", [accountIds]);
        return new Map(rows.map((row) => [row.id, row.login_id]));
    }

    private async character(params: URLSearchParams) {
        const row = await this.characters.row(this.number(params, "id"));
        if (row == null) {
            throw new Refusal("없는 유저입니다.", 404);
        }
        return row;
    }

    private scope(params: URLSearchParams): number[] {
        return params.get("world") == null ? this.worlds.ids : [this.world(params)];
    }

    private world(params: URLSearchParams): number {
        return this.worlds.require(this.number(params, "world"));
    }

    private page(params: URLSearchParams): number {
        const page = Number(params.get("page") ?? 1);
        return Number.isInteger(page) && page > 0 ? Math.min(page, 10_000) : 1;
    }

    private number(params: URLSearchParams, name: string): number {
        const value = Number(params.get(name) ?? Number.NaN);
        if (!Number.isInteger(value) || value < 0 || value > 2_147_483_647) {
            throw new Refusal(`${name} 값이 올바르지 않습니다.`);
        }
        return value;
    }
}
