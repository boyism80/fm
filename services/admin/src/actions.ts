import {
    CashCouponKind,
    CashShopResult,
    ParcelResult,
    type CashItem,
    type Inventory,
} from "@fm/shared/protobuf/generated/fminternal/internal_service";
import type { AccountRepository } from "@fm/shared/repos/account-repository";
import { ClaimVerdict, type ClaimRepository } from "@fm/shared/repos/claim-repository";
import type { PlayerNpcRepository } from "@fm/shared/repos/player-npc-repository";
import type { UnifiedRepository } from "@fm/shared/repos/unified-repository";
import type { AccountModel } from "@fm/shared/types/repository-models";
import type { Characters, Person } from "./characters";
import type { GameData, ItemInfo } from "./game-data";
import type { Internal } from "./internal";
import { ROLE_ADMIN, ROLE_USER } from "./operators";
import type { Reads } from "./reads";
import { Refusal } from "./refusal";
import type { UniqueIds } from "./unique-id";
import type { Worlds } from "./worlds";

const DAY_MS = 24 * 60 * 60 * 1000;
const MAX_INT = 2_147_483_647;
const MAX_TARGETS = 100;
const MAX_COUPONS = 100;
const PARCEL_MESSAGE_LENGTH = 200;
const GIFT_MESSAGE_LENGTH = 73;
const NOTICE_LENGTH = 200;
const REASON_LENGTH = 200;
const PET_FULLNESS = 100;
const CASH_INVENTORY = 5;
const EQUIPMENT_INVENTORY = 1;
// A channel does not show the notice it sent itself, so the tool sends as none of them.
const NO_CHANNEL = 0xffff_ffff;
const SCROLLING_NOTICE = 4;
const NOTICE_TYPES: Record<string, number> = { chat: 0, popup: 1, scroll: SCROLLING_NOTICE };
const COUPON_KINDS: Record<string, CashCouponKind> = {
    nx: CashCouponKind.CASH_COUPON_KIND_NX_CASH,
    point: CashCouponKind.CASH_COUPON_KIND_MAPLE_POINT,
    item: CashCouponKind.CASH_COUPON_KIND_ITEM,
    meso: CashCouponKind.CASH_COUPON_KIND_MESO,
};
const PARCEL_SAYS: Partial<Record<ParcelResult, string>> = {
    [ParcelResult.PARCEL_RESULT_RECIPIENT_NOT_FOUND]: "받는 캐릭터가 없습니다.",
    [ParcelResult.PARCEL_RESULT_RECIPIENT_FULL]: "택배함이 가득 찼습니다.",
    [ParcelResult.PARCEL_RESULT_ONE_OF_A_KIND]: "하나만 가질 수 있는 아이템을 이미 가지고 있습니다.",
};
const GIFT_SAYS: Partial<Record<CashShopResult, string>> = {
    [CashShopResult.CASH_SHOP_RESULT_NOT_FOUND]: "받는 캐릭터가 없습니다.",
    [CashShopResult.CASH_SHOP_RESULT_SAME_ACCOUNT]: "자기 계정에는 선물할 수 없습니다.",
    [CashShopResult.CASH_SHOP_RESULT_GENDER]: "성별이 맞지 않는 아이템입니다.",
    [CashShopResult.CASH_SHOP_RESULT_RECIPIENT_LOCKER_FULL]: "캐시 보관함이 가득 찼습니다.",
};

type Body = Record<string, unknown>;
type Outcome = { name: string; worldId: number; error: string | null };
type Send = (target: Person, requestId: string) => Promise<string | null>;

function text(body: Body, name: string, label: string, max: number, required = true): string {
    const value = typeof body[name] === "string" ? body[name].trim() : "";
    if (required && value === "") {
        throw new Refusal(`비어 있는 칸이 있습니다: ${label}`);
    }
    if ([...value].length > max) {
        throw new Refusal(`너무 깁니다: ${label}, ${max}자까지`);
    }
    return value;
}

function whole(body: Body, name: string, label: string, min: number, max: number): number {
    const value = body[name];
    if (typeof value !== "number" || !Number.isInteger(value) || value < min || value > max) {
        throw new Refusal(
            `맞지 않는 값입니다: ${label}, ${min.toLocaleString("ko-KR")}~${max.toLocaleString("ko-KR")}`,
        );
    }
    return value;
}

export class Actions {
    constructor(
        private readonly internal: Internal,
        private readonly worlds: Worlds,
        private readonly characters: Characters,
        private readonly reads: Reads,
        private readonly gameData: GameData,
        private readonly uniqueIds: UniqueIds,
        private readonly accounts: AccountRepository,
        private readonly unified: UnifiedRepository,
        private readonly playerNpcs: PlayerNpcRepository,
        private readonly claims: ClaimRepository,
    ) {}

    async main(operator: AccountModel, body: Body) {
        const characterId = whole(body, "characterId", "캐릭터", 1, MAX_INT);
        const character = await this.characters.row(characterId);
        if (character?.account_id !== operator.accountId) {
            throw new Refusal("이 계정의 캐릭터가 아닙니다.");
        }
        await this.accounts.setMainCharacter(operator.accountId, characterId);
        return {};
    }

    async give(operator: AccountModel, body: Body): Promise<Outcome[]> {
        const targets = Array.isArray(body.targets) ? (body.targets as { id: number; requestId: string }[]) : [];
        if (targets.length === 0 || targets.length > MAX_TARGETS) {
            throw new Refusal(`받는 캐릭터는 1~${MAX_TARGETS}명이어야 합니다.`);
        }
        if (targets.some(({ requestId }) => !/^[1-9]\d{0,19}$/.test(requestId))) {
            throw new Refusal("받는 캐릭터를 다시 찾아 주세요.");
        }
        const send = await this.sending(operator, body);
        const people = new Map((await this.characters.byIds(targets.map(({ id }) => id))).map((one) => [one.id, one]));
        const outcomes: Outcome[] = [];
        for (const { id, requestId } of targets) {
            const target = people.get(id);
            if (target === undefined) {
                outcomes.push({ name: `캐릭터 ${id}`, worldId: 0, error: "없는 캐릭터입니다." });
                continue;
            }
            const error = await send(target, requestId).catch((failure: unknown) => {
                if (failure instanceof Refusal) {
                    return failure.message;
                }
                throw failure;
            });
            outcomes.push({ name: target.name, worldId: target.worldId, error });
        }
        return outcomes;
    }

    async notice(_operator: AccountModel, body: Body) {
        const message = text(body, "message", "내용", NOTICE_LENGTH);
        const messageType = NOTICE_TYPES[String(body.kind)];
        if (messageType === undefined) {
            throw new Refusal("보이는 방식을 골라 주세요.");
        }
        return this.sendNotice(body, messageType, message);
    }

    async endNotice(_operator: AccountModel, body: Body) {
        return this.sendNotice(body, SCROLLING_NOTICE, "");
    }

    private sendNotice(body: Body, messageType: number, message: string) {
        return this.inWorlds(body, async (worldId) => {
            const { ok } = await this.internal.call(this.internal.client.broadcastNotice, {
                worldId,
                sourceChannelId: NO_CHANNEL,
                messageType,
                message,
                megaEar: false,
                nextLines: [],
                item: Buffer.alloc(0),
                adminsOnly: false,
            });
            return ok ? {} : null;
        });
    }

    async coupons(_operator: AccountModel, body: Body) {
        const kind = COUPON_KINDS[String(body.kind)];
        if (kind === undefined) {
            throw new Refusal("쿠폰 종류를 골라 주세요.");
        }
        const value = whole(body, "value", "값", 1, MAX_INT);
        const count = whole(body, "count", "장수", 1, MAX_COUPONS);
        if (kind === CashCouponKind.CASH_COUPON_KIND_ITEM && this.gameData.commodity(value) == null) {
            throw new Refusal("캐시샵에 없는 상품입니다.");
        }
        return this.inWorlds(body, (worldId) =>
            this.internal.call(this.internal.client.createCashCoupons, { worldId, kind, value, count }),
        );
    }

    async time(_operator: AccountModel, body: Body) {
        const worldId = this.worlds.require(Number(body.worldId));
        const reset = body.reset === true;
        const datetime = reset ? "" : String(body.datetime ?? "");
        if (!reset && !/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/.test(datetime)) {
            throw new Refusal("바꿀 시간을 적어 주세요.");
        }
        this.need((await this.internal.call(this.internal.client.setServerDateTime, { worldId, datetime, reset })).ok);
        return {};
    }

    async mute(_operator: AccountModel, body: Body) {
        const target = await this.target(body);
        const days = whole(body, "days", "기간", 0, 365);
        const { ok } = await this.internal.call(this.internal.client.setAccountChatBlocked, {
            worldId: target.world_id,
            characterName: target.name,
            days,
        });
        this.need(ok);
        return {};
    }

    async ban(operator: AccountModel, body: Body) {
        const target = await this.target(body);
        const reason = text(body, "reason", "이유", REASON_LENGTH);
        this.needOther(operator, target.account_id);
        const { ok } = await this.internal.call(this.internal.client.setAccountBanned, {
            accountId: target.account_id,
            reason,
        });
        this.need(ok);
        return {};
    }

    async judgeClaim(operator: AccountModel, body: Body) {
        const claimId = whole(body, "claimId", "신고", 1, MAX_INT);
        const verdict = body.isFalse === true ? ClaimVerdict.FALSE : ClaimVerdict.DONE;
        this.need(await this.claims.judge(claimId, verdict, operator.accountId));
        return {};
    }

    async role(operator: AccountModel, body: Body) {
        const loginId = text(body, "loginId", "로그인 ID", 64);
        const identity = await this.unified.findAccountByLoginId(loginId);
        if (identity == null) {
            throw new Refusal("없는 계정입니다.");
        }
        this.needOther(operator, identity.id);
        const { ok } = await this.internal.call(this.internal.client.setAccountRole, {
            accountId: identity.id,
            role: body.admin === true ? ROLE_ADMIN : ROLE_USER,
        });
        this.need(ok);
        return {};
    }

    async npcLook(_operator: AccountModel, body: Body) {
        const worldId = this.worlds.require(Number(body.worldId));
        const npcId = whole(body, "npcId", "NPC", 1, MAX_INT);
        const npc = (await this.playerNpcs.list(worldId)).find((one) => one.npc_id === npcId);
        const character = npc === undefined ? null : await this.characters.row(npc.character_id);
        if (npc === undefined || character == null) {
            throw new Refusal("NPC의 캐릭터가 없습니다.");
        }
        const worn = (await this.characters.worn(worldId, [character.id])).get(character.id) ?? [];
        const { updated } = await this.internal.call(this.internal.client.updatePlayerNpc, {
            worldId,
            npc: {
                npcId,
                characterId: character.id,
                name: character.name,
                gender: character.gender,
                skin: character.skin_color,
                face: character.face,
                hair: character.hair,
                equips: worn,
                mapId: npc.map_id,
                x: npc.x,
                y: npc.y,
            },
        });
        this.need(updated);
        return {};
    }

    async npcRemove(_operator: AccountModel, body: Body) {
        const worldId = this.worlds.require(Number(body.worldId));
        const npcId = whole(body, "npcId", "NPC", 1, MAX_INT);
        const { removed } = await this.internal.call(this.internal.client.removePlayerNpc, { worldId, npcId });
        this.need(removed);
        return {};
    }

    private async sending(operator: AccountModel, body: Body): Promise<Send> {
        if (body.kind === "cash") {
            const amount = whole(body, "amount", "금액", 1, MAX_INT);
            const isPoint = body.currency === "point";
            return async ({ worldId, accountId }) => {
                await this.internal.call(this.internal.client.addCash, {
                    worldId,
                    accountId,
                    nxCash: isPoint ? 0 : amount,
                    maplePoint: isPoint ? amount : 0,
                });
                return null;
            };
        }

        const { main: sender } = await this.reads.mine(operator);
        if (sender == null) {
            throw new Refusal("대표 캐릭터를 먼저 정해 주세요.");
        }
        if (body.kind === "gift") {
            return this.sendingGift(operator, sender, body);
        }
        const message = text(body, "message", "함께 적을 말", PARCEL_MESSAGE_LENGTH, false);
        if (body.kind === "meso") {
            const meso = whole(body, "amount", "메소", 1, MAX_INT);
            return (target, requestId) => this.sendParcel(sender, target, requestId, { meso, message });
        }
        if (body.kind !== "item") {
            throw new Refusal("지급 방법을 골라 주세요.");
        }
        const info = await this.gameData.itemInfo(whole(body, "itemId", "아이템", 1, MAX_INT));
        if (info == null) {
            throw new Refusal("없는 아이템입니다.");
        }
        const count = whole(body, "count", "개수", 1, info.isPet ? 1 : info.slotMax);
        return (target, requestId) =>
            this.sendParcel(sender, target, requestId, {
                meso: 0,
                message,
                item: this.newItem(info, target, count, info.isPet ? info.lifeDays : 0),
                oneOfAKind: info.oneOfAKind,
            });
    }

    private async sendingGift(operator: AccountModel, sender: Person, body: Body): Promise<Send> {
        const message = text(body, "message", "함께 적을 말", GIFT_MESSAGE_LENGTH);
        const commodity = this.gameData.commodity(whole(body, "sn", "상품", 1, MAX_INT));
        const info = commodity == null ? null : await this.gameData.itemInfo(commodity.itemId);
        if (commodity == null || info == null) {
            throw new Refusal("캐시샵에 없는 상품입니다.");
        }
        const days = commodity.periodDays > 0 ? commodity.periodDays : info.isPet ? info.lifeDays : 0;
        return async (target, requestId) => {
            const item: CashItem = {
                commoditySn: commodity.sn,
                buyerName: sender.name,
                item: this.newItem(info, target, commodity.count, days, true),
            };
            const { result } = await this.internal.call(this.internal.client.giftCashItem, {
                worldId: target.worldId,
                accountId: operator.accountId,
                recipientName: target.name,
                message,
                price: 0,
                gender: commodity.gender,
                items: [item],
                requestId,
            });
            return result === CashShopResult.CASH_SHOP_RESULT_OK
                ? null
                : (GIFT_SAYS[result] ?? "선물을 보내지 못했습니다.");
        };
    }

    private async sendParcel(
        sender: Person,
        target: Person,
        requestId: string,
        given: { meso: number; message: string; item?: Inventory; oneOfAKind?: boolean },
    ): Promise<string | null> {
        const { result } = await this.internal.call(this.internal.client.sendParcel, {
            worldId: target.worldId,
            parcel: {
                parcelId: 0,
                receiverId: target.id,
                senderName: sender.name,
                meso: given.meso,
                quick: true,
                message: given.message,
                sentAtUnixMs: 0,
                item: given.item,
            },
            oneOfAKind: given.oneOfAKind ?? false,
            requestId,
            system: true,
        });
        return result === ParcelResult.PARCEL_RESULT_OK ? null : (PARCEL_SAYS[result] ?? "택배를 보내지 못했습니다.");
    }

    private newItem(info: ItemInfo, target: Person, count: number, days: number, inLocker = false): Inventory {
        return {
            uniqueId: inLocker || info.isCash || info.isPet ? this.uniqueIds.next(target.worldId) : undefined,
            ownerId: target.id,
            itemId: info.itemId,
            slot: 0,
            count,
            expirationUnixMs: days > 0 ? Date.now() + days * DAY_MS : 0,
            enhanceChance: info.inventoryType === EQUIPMENT_INVENTORY ? info.enhanceChance : 0,
            enhanceCount: 0,
            flag: 0,
            skillBonus: 0,
            ownerName: "",
            inventoryType: info.isPet ? CASH_INVENTORY : info.inventoryType,
            pet: info.isPet
                ? {
                      name: info.name,
                      level: 1,
                      closeness: 0,
                      fullness: PET_FULLNESS,
                      speed: 0,
                      skills: info.petSkills,
                      secondsLeft: info.limitedLife,
                      exceptions: [],
                  }
                : undefined,
            marriageId: 0,
        };
    }

    private async inWorlds<Reply extends object>(body: Body, act: (worldId: number) => Promise<Reply | null>) {
        const worldIds = Array.isArray(body.worldIds) ? [...new Set(body.worldIds.map(Number))] : [];
        if (worldIds.length === 0) {
            throw new Refusal("월드를 골라 주세요.");
        }
        worldIds.forEach((worldId) => this.worlds.require(worldId));
        return Promise.all(
            worldIds.map(async (worldId) => {
                const reply = await act(worldId).catch((failure: unknown) => {
                    if (failure instanceof Refusal) {
                        return failure;
                    }
                    throw failure;
                });
                if (reply == null || reply instanceof Refusal) {
                    return { worldId, error: reply?.message ?? "보내지 못했습니다." };
                }
                return { worldId, error: null, ...reply };
            }),
        );
    }

    private async target(body: Body) {
        const character = await this.characters.row(whole(body, "characterId", "캐릭터", 1, MAX_INT));
        if (character == null) {
            throw new Refusal("없는 캐릭터입니다.");
        }
        return character;
    }

    private need(done: boolean): void {
        if (!done) {
            throw new Refusal("바꾸지 못했습니다. 화면을 새로 고쳐 확인해 주세요.");
        }
    }

    private needOther(operator: AccountModel, accountId: number): void {
        if (operator.accountId === accountId) {
            throw new Refusal("자기 계정에는 할 수 없습니다.");
        }
    }
}
