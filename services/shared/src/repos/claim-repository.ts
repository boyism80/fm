import type { Pool } from "pg";
import type { InternalContext } from "../context/internal-context";
import type { RepositoryTxOptions } from "../types/repository-contracts";
import { RequestRepository } from "./request-repository";

export enum ClaimVerdict {
    WAITING = 0,
    DONE = 1,
    FALSE = 2,
}

export type NewClaim = {
    worldId: number;
    claimantAccountId: number;
    claimantCharacterId: number;
    claimantName: string;
    targetAccountId: number;
    targetCharacterId: number;
    targetName: string;
    kind: number;
    description: string;
    chatLog: string | null;
    channelId: number;
    mapId: number;
};

export type ClaimRow = {
    id: number;
    claimant_character_id: number;
    claimant_name: string;
    target_name: string;
    kind: number;
    description: string;
    chat_log: string | null;
    channel_id: number;
    map_id: number;
    created_at: Date;
    verdict: ClaimVerdict;
    judged_by: number | null;
    judged_at: Date | null;
};

export type ClaimedRow = {
    target_character_id: number;
    target_name: string;
    world_id: number;
    claims: number;
    claimants: number;
    kinds: number[];
    last: Date;
};

export type ClaimFilter = {
    worldIds: number[];
    verdict: ClaimVerdict;
    kind: number | null;
    /** A LIKE pattern for the name of the target. */
    name: string;
};

export class ClaimRepository {
    private readonly ctx: InternalContext;

    constructor(internalContext: InternalContext) {
        this.ctx = internalContext;
    }

    async insert(claim: NewClaim, options: RepositoryTxOptions = {}): Promise<void> {
        await this.ctx.pgClient(this.pool(), options).query(
            `INSERT INTO claims (world_id, claimant_account_id, claimant_character_id, claimant_name, target_account_id,
                                 target_character_id, target_name, kind, description, chat_log, channel_id, map_id)
             VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
            [
                claim.worldId,
                claim.claimantAccountId,
                claim.claimantCharacterId,
                claim.claimantName,
                claim.targetAccountId,
                claim.targetCharacterId,
                claim.targetName,
                claim.kind,
                claim.description,
                claim.chatLog,
                claim.channelId,
                claim.mapId,
            ],
        );
    }

    async countSince(claimantCharacterId: number, since: Date): Promise<number> {
        const { rows } = await this.pool().query(
            "SELECT COUNT(*)::int AS total FROM claims WHERE claimant_character_id = $1 AND created_at >= $2",
            [claimantCharacterId, since],
        );
        return rows[0].total;
    }

    async hasFalseSince(claimantAccountId: number, since: Date): Promise<boolean> {
        const { rowCount } = await this.pool().query(
            "SELECT 1 FROM claims WHERE claimant_account_id = $1 AND verdict = $2 AND judged_at >= $3 LIMIT 1",
            [claimantAccountId, ClaimVerdict.FALSE, since],
        );
        return (rowCount ?? 0) > 0;
    }

    async countWaiting(worldIds: number[]): Promise<number> {
        const { rows } = await this.pool().query(
            "SELECT COUNT(*)::int AS total FROM claims WHERE verdict = $1 AND world_id = ANY($2::int[])",
            [ClaimVerdict.WAITING, worldIds],
        );
        return rows[0].total;
    }

    async listTargets(
        { worldIds, verdict, kind, name }: ClaimFilter,
        limit: number,
    ): Promise<{ total: number; rows: ClaimedRow[] }> {
        const where = `FROM claims WHERE world_id = ANY($1::int[]) AND verdict = $2
            AND ($3::int IS NULL OR kind = $3) AND target_name ILIKE $4`;
        const values = [worldIds, verdict, kind, name];
        const [count, found] = await Promise.all([
            this.pool().query(`SELECT COUNT(DISTINCT target_character_id)::int AS total ${where}`, values),
            this.pool().query(
                `SELECT target_character_id, MAX(target_name) AS target_name, MAX(world_id) AS world_id,
                        COUNT(*)::int AS claims, COUNT(DISTINCT claimant_account_id)::int AS claimants,
                        ARRAY_AGG(DISTINCT kind::int) AS kinds, MAX(created_at) AS last
                 ${where} GROUP BY target_character_id ORDER BY last DESC, target_character_id LIMIT $5`,
                [...values, limit],
            ),
        ]);
        return { total: count.rows[0].total, rows: found.rows };
    }

    async listAgainst(targetCharacterId: number, limit: number): Promise<ClaimRow[]> {
        const { rows } = await this.pool().query(
            `SELECT id, claimant_character_id, claimant_name, target_name, kind, description, chat_log, channel_id,
                    map_id, created_at, verdict, judged_by, judged_at
             FROM claims WHERE target_character_id = $1 ORDER BY verdict <> $2, created_at DESC LIMIT $3`,
            [targetCharacterId, ClaimVerdict.WAITING, limit],
        );
        return rows;
    }

    async judge(id: number, verdict: ClaimVerdict, accountId: number): Promise<boolean> {
        const { rowCount } = await this.pool().query(
            `UPDATE claims SET verdict = $2, judged_by = $3, judged_at = NOW() WHERE id = $1`,
            [id, verdict, accountId],
        );
        return (rowCount ?? 0) > 0;
    }

    private pool() {
        return this.ctx.getPgUnifiedPool();
    }
}

export class ClaimFileRequestRepository extends RequestRepository {
    protected readonly kind = "claim_file";

    protected override pool(): Pool {
        return this.ctx.getPgUnifiedPool();
    }
}
