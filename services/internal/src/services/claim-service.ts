import { guildWeek, guildWeekStart } from "@fm/shared/guild-week";
import {
    FileClaimResult,
    type FileClaimReply,
    type FileClaimRequest,
} from "@fm/shared/protobuf/generated/fminternal/internal_service";
import type { InternalContext } from "@fm/shared/context/internal-context";
import type { ClaimFileRequestRepository, ClaimRepository } from "@fm/shared/repos/claim-repository";
import type { UnifiedRepository } from "@fm/shared/repos/unified-repository";
import type { DistributedLockService } from "./distributed-lock-service";

// An account whose report an operator found false cannot report for this long.
const FALSE_CLAIM_BLOCK_MS = 30 * 24 * 60 * 60 * 1000;

const refused = (result: FileClaimResult): FileClaimReply => ({ result, left: 0 });

export class ClaimService {
    private readonly ctx: InternalContext;
    private readonly claimRepo: ClaimRepository;
    private readonly fileRequestRepo: ClaimFileRequestRepository;
    private readonly unifiedRepo: UnifiedRepository;
    private readonly distributedLockService: DistributedLockService;

    constructor(
        internalContext: InternalContext,
        claimRepository: ClaimRepository,
        claimFileRequestRepository: ClaimFileRequestRepository,
        unifiedRepository: UnifiedRepository,
        distributedLockService: DistributedLockService,
    ) {
        this.ctx = internalContext;
        this.claimRepo = claimRepository;
        this.fileRequestRepo = claimFileRequestRepository;
        this.unifiedRepo = unifiedRepository;
        this.distributedLockService = distributedLockService;
    }

    async file(request: FileClaimRequest): Promise<FileClaimReply> {
        await using _lock = await this.distributedLockService.acquireUnifiedLock(`claim:c${request.characterId}`);
        const now = Date.now();
        const weekStart = new Date(guildWeekStart(guildWeek(now)));
        const filed = await this.claimRepo.countSince(request.characterId, weekStart);
        if ((await this.fileRequestRepo.find(request.worldId, request.characterId, request.requestId)) != null) {
            return {
                result: FileClaimResult.FILE_CLAIM_RESULT_OK,
                left: Math.max(request.weeklyLimit - filed, 0),
            };
        }

        const target = await this.unifiedRepo.findCharacterNameEntry(request.targetName);
        if (target?.world_id !== request.worldId || target.account_id === request.accountId) {
            return refused(FileClaimResult.FILE_CLAIM_RESULT_TARGET_NOT_FOUND);
        }
        if (await this.claimRepo.hasFalseSince(request.accountId, new Date(now - FALSE_CLAIM_BLOCK_MS))) {
            return refused(FileClaimResult.FILE_CLAIM_RESULT_FALSE_CLAIMANT);
        }
        if (filed >= request.weeklyLimit) {
            return refused(FileClaimResult.FILE_CLAIM_RESULT_LIMIT_REACHED);
        }

        const claim = {
            worldId: request.worldId,
            claimantAccountId: request.accountId,
            claimantCharacterId: request.characterId,
            claimantName: request.characterName,
            targetAccountId: target.account_id,
            targetCharacterId: target.character_id,
            targetName: target.name,
            kind: request.kind,
            description: request.description,
            chatLog: request.chatLog ?? null,
            channelId: request.channelId,
            mapId: request.mapId,
        };
        await this.ctx.withPgUnifiedTransaction(async (txClient) => {
            await this.claimRepo.insert(claim, { txClient });
            await this.fileRequestRepo.insert(request.worldId, request.characterId, request.requestId, {}, txClient);
        });
        return { result: FileClaimResult.FILE_CLAIM_RESULT_OK, left: request.weeklyLimit - filed - 1 };
    }
}
