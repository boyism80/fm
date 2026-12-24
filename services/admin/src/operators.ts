import { createHash, randomBytes } from "node:crypto";
import bcrypt from "bcrypt";
import type { InternalContext } from "@fm/shared/context/internal-context";
import type { AccountRepository } from "@fm/shared/repos/account-repository";
import type { UnifiedRepository } from "@fm/shared/repos/unified-repository";
import type { AccountModel } from "@fm/shared/types/repository-models";

export const ROLE_USER = 0;
export const ROLE_ADMIN = 1;

const SESSION_SECONDS = 8 * 60 * 60;
const ATTEMPT_SECONDS = 15 * 60;
const MAX_ACCOUNT_ATTEMPTS = 10;
const MAX_ADDRESS_ATTEMPTS = 30;
// Compared with when there is no such account, so that the answer takes as long as for one that exists.
const NO_ACCOUNT_HASH = bcrypt.hashSync(randomBytes(16).toString("hex"), 10);

const isOperator = (account: AccountModel | null) =>
    account != null && account.role === ROLE_ADMIN && !account.isBanned;
const sessionKey = (token: string) => `fm:admin:session:${createHash("sha256").update(token).digest("hex")}`;

/** Who may use the tool: accounts with the admin role that are not banned, looked up again at every request. */
export class Operators {
    constructor(
        private readonly ctx: InternalContext,
        private readonly accounts: AccountRepository,
        private readonly unified: UnifiedRepository,
    ) {}

    /** Gives the token of a new session, or null without telling which part was wrong. */
    async login(loginId: string, password: string, address: string): Promise<string | null> {
        const accountAttempts = `fm:admin:attempts:account:${loginId.toLowerCase()}`;
        const allowed =
            (await this.countAttempt(`fm:admin:attempts:address:${address}`)) <= MAX_ADDRESS_ATTEMPTS &&
            (await this.countAttempt(accountAttempts)) <= MAX_ACCOUNT_ATTEMPTS;
        if (!allowed) {
            return null;
        }

        const identity = await this.unified.findAccountByLoginId(loginId);
        const account = identity == null ? null : await this.accounts.get(identity.id);
        const matches = await bcrypt.compare(password, account?.passwordHash ?? NO_ACCOUNT_HASH);
        if (account == null || !matches || !isOperator(account)) {
            return null;
        }

        const { client } = this.ctx.getRedisUnifiedAccess();
        const token = randomBytes(32).toString("base64url");
        await client.set(sessionKey(token), String(account.accountId), "EX", SESSION_SECONDS);
        await client.del(accountAttempts);
        return token;
    }

    async find(token: string): Promise<AccountModel | null> {
        const { client } = this.ctx.getRedisUnifiedAccess();
        const accountId = await client.getex(sessionKey(token), "EX", SESSION_SECONDS);
        if (accountId == null) {
            return null;
        }
        const account = await this.accounts.get(Number(accountId));
        return isOperator(account) ? account : null;
    }

    async logout(token: string): Promise<void> {
        await this.ctx.getRedisUnifiedAccess().client.del(sessionKey(token));
    }

    private async countAttempt(key: string): Promise<number> {
        const { client } = this.ctx.getRedisUnifiedAccess();
        const replies = await client.multi().set(key, 0, "EX", ATTEMPT_SECONDS, "NX").incr(key).exec();
        return Number(replies?.[1]?.[1] ?? Number.MAX_SAFE_INTEGER);
    }
}
