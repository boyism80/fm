import fs from "node:fs";
import type { IncomingMessage, ServerResponse } from "node:http";
import path from "node:path";
import { pipeline } from "node:stream/promises";
import type { AccountModel } from "@fm/shared/types/repository-models";
import type { Actions } from "./actions";
import type { Operators } from "./operators";
import type { Reads } from "./reads";
import { Refusal } from "./refusal";

const COOKIE = "fm_admin";
const MAX_BODY = 64 * 1024;
const TYPES: Record<string, string> = {
    ".html": "text/html; charset=utf-8",
    ".js": "text/javascript; charset=utf-8",
    ".css": "text/css; charset=utf-8",
    ".json": "application/json; charset=utf-8",
    ".png": "image/png",
    ".ico": "image/x-icon",
};
const HEADERS = {
    "Content-Security-Policy": [
        "default-src 'self'",
        "style-src 'self' 'unsafe-inline' https://cdn.jsdelivr.net",
        "font-src https://cdn.jsdelivr.net",
        "frame-ancestors 'none'",
        "form-action 'self'",
        "base-uri 'none'",
    ].join("; "),
    "Referrer-Policy": "no-referrer",
    "X-Content-Type-Options": "nosniff",
};

type Folders = { web: string; art: string; icon: string };
type Read = (params: URLSearchParams) => Promise<unknown>;
type Act = (operator: AccountModel, body: Record<string, unknown>) => Promise<unknown>;

export class Site {
    private readonly gets: Map<string, Read>;
    private readonly posts: Map<string, Act>;

    constructor(
        private readonly operators: Operators,
        private readonly reads: Reads,
        actions: Actions,
        private readonly folders: Folders,
    ) {
        this.gets = new Map<string, Read>([
            ["state", () => reads.state()],
            ["summary", (params) => reads.summary(params)],
            ["users", (params) => reads.users(params)],
            ["people", (params) => reads.people(params)],
            ["user", (params) => reads.user(params)],
            ["user/items", (params) => reads.userItems(params)],
            ["user/growth", (params) => reads.userGrowth(params)],
            ["user/social", (params) => reads.userSocial(params)],
            ["user/cash", (params) => reads.userCash(params)],
            ["user/account", (params) => reads.userAccount(params)],
            ["guilds", (params) => reads.guilds(params)],
            ["guild", (params) => reads.guild(params)],
            ["ranking", (params) => reads.ranking(params)],
            ["items", (params) => reads.items(params)],
            ["commodities", (params) => reads.commodities(params)],
            ["shops", (params) => reads.shops(params)],
            ["coupons", (params) => reads.coupons(params)],
            ["npcs", (params) => reads.npcs(params)],
            ["claims", (params) => reads.claimed(params)],
            ["claims/against", (params) => reads.claimsAgainst(params)],
            ["failures", (params) => reads.failures(params)],
            ["operators", (params) => reads.operators(params)],
        ]);
        this.posts = new Map<string, Act>([
            ["main", (operator, body) => actions.main(operator, body)],
            ["give", (operator, body) => actions.give(operator, body)],
            ["notice", (operator, body) => actions.notice(operator, body)],
            ["notice/end", (operator, body) => actions.endNotice(operator, body)],
            ["coupons", (operator, body) => actions.coupons(operator, body)],
            ["time", (operator, body) => actions.time(operator, body)],
            ["mute", (operator, body) => actions.mute(operator, body)],
            ["ban", (operator, body) => actions.ban(operator, body)],
            ["claims/judge", (operator, body) => actions.judgeClaim(operator, body)],
            ["role", (operator, body) => actions.role(operator, body)],
            ["npc/look", (operator, body) => actions.npcLook(operator, body)],
            ["npc/remove", (operator, body) => actions.npcRemove(operator, body)],
        ]);
    }

    async answer(request: IncomingMessage, response: ServerResponse): Promise<void> {
        for (const [name, value] of Object.entries(HEADERS)) {
            response.setHeader(name, value);
        }
        try {
            const url = new URL(request.url ?? "/", "http://admin");
            if (url.pathname.startsWith("/api/")) {
                await this.answerApi(url.pathname.slice("/api/".length), url.searchParams, request, response);
                return;
            }
            await this.sendFile(url.pathname, request, response);
        } catch (error) {
            const refused = error instanceof Refusal;
            if (!refused) {
                console.error(`[admin] ${request.method} ${request.url?.split("?")[0]}`, error);
            }
            if (response.headersSent) {
                response.destroy();
                return;
            }
            this.sendJson(response, refused ? error.status : 500, {
                error: refused ? error.message : "서버에서 문제가 생겼습니다. 로그를 확인해 주세요.",
            });
        }
    }

    private async answerApi(name: string, params: URLSearchParams, request: IncomingMessage, response: ServerResponse) {
        if (name === "login" && request.method === "POST") {
            await this.login(request, response);
            return;
        }
        const token = this.token(request);
        const operator = token === "" ? null : await this.operators.find(token);
        if (operator == null) {
            throw new Refusal("로그인해 주세요.", 401);
        }
        if (name === "logout" && request.method === "POST") {
            await this.operators.logout(token);
            this.setCookie(response, "", 0);
            console.log(`[admin] logout ${operator.loginId}`);
            this.sendJson(response, 200, {});
            return;
        }
        if (name === "me" && request.method === "GET") {
            this.sendJson(response, 200, {
                accountId: operator.accountId,
                loginId: operator.loginId,
                ...(await this.reads.mine(operator)),
                hasArt: fs.existsSync(this.folders.art),
            });
            return;
        }
        const read = request.method === "GET" ? this.gets.get(name) : undefined;
        if (read !== undefined) {
            this.sendJson(response, 200, await read(params));
            return;
        }
        const act = request.method === "POST" ? this.posts.get(name) : undefined;
        if (act === undefined) {
            throw new Refusal("없는 주소입니다.", 404);
        }
        const body = await this.body(request);
        const reply = await act(operator, body);
        console.log(`[admin] ${operator.loginId} ${name} ${JSON.stringify(body)} -> ${JSON.stringify(reply)}`);
        this.sendJson(response, 200, reply);
    }

    private async login(request: IncomingMessage, response: ServerResponse) {
        const { loginId, password } = await this.body(request);
        const address = request.socket.remoteAddress ?? "";
        if (typeof loginId !== "string" || typeof password !== "string") {
            throw new Refusal("로그인 ID와 비밀번호를 적어 주세요.");
        }
        const token = await this.operators.login(loginId.trim(), password, address);
        console.log(`[admin] login ${JSON.stringify(loginId)} from ${address}: ${token == null ? "refused" : "ok"}`);
        if (token == null) {
            throw new Refusal(
                "로그인할 수 없습니다. ID와 비밀번호를 확인해 주세요. 여러 번 틀리면 15분 뒤에 다시 할 수 있습니다.",
                403,
            );
        }
        this.setCookie(response, token);
        this.sendJson(response, 200, {});
    }

    private token(request: IncomingMessage): string {
        const cookies = (request.headers.cookie ?? "").split("; ");
        return cookies.find((cookie) => cookie.startsWith(`${COOKIE}=`))?.slice(COOKIE.length + 1) ?? "";
    }

    private setCookie(response: ServerResponse, token: string, seconds?: number) {
        const age = seconds === undefined ? "" : `; Max-Age=${seconds}`;
        response.setHeader("Set-Cookie", `${COOKIE}=${token}; HttpOnly; SameSite=Strict; Path=/${age}`);
    }

    private sendJson(response: ServerResponse, status: number, value: unknown) {
        response.writeHead(status, { "Content-Type": "application/json; charset=utf-8", "Cache-Control": "no-store" });
        response.end(JSON.stringify(value));
    }

    /** Only JSON is taken, which a form of another site cannot send. */
    private async body(request: IncomingMessage): Promise<Record<string, unknown>> {
        if (!request.headers["content-type"]?.startsWith("application/json")) {
            throw new Refusal("JSON만 받습니다.", 415);
        }
        const chunks: Buffer[] = [];
        let size = 0;
        for await (const chunk of request as AsyncIterable<Buffer>) {
            size += chunk.length;
            if (size > MAX_BODY) {
                throw new Refusal("보낸 내용이 너무 큽니다.", 413);
            }
            chunks.push(chunk);
        }
        try {
            const value: unknown = JSON.parse(Buffer.concat(chunks).toString("utf8"));
            if (typeof value === "object" && value != null && !Array.isArray(value)) {
                return value as Record<string, unknown>;
            }
        } catch {
            // Falls through to the same answer as a value that is no object.
        }
        throw new Refusal("보낸 내용을 읽을 수 없습니다.");
    }

    private async sendFile(pathname: string, request: IncomingMessage, response: ServerResponse) {
        if (request.method !== "GET" && request.method !== "HEAD") {
            throw new Refusal("없는 주소입니다.", 404);
        }
        const isArt = pathname.startsWith("/art/");
        if (isArt && (await this.operators.find(this.token(request))) == null) {
            throw new Refusal("로그인해 주세요.", 401);
        }
        const file = pathname === "/fm.ico" ? this.folders.icon : this.fileIn(pathname, isArt);
        const stat = file == null ? null : await fs.promises.stat(file).catch(() => null);
        if (file == null || stat == null || !stat.isFile()) {
            throw new Refusal("없는 파일입니다.", 404);
        }
        const tag = `"${stat.size.toString(36)}-${Math.trunc(stat.mtimeMs).toString(36)}"`;
        response.setHeader("ETag", tag);
        response.setHeader("Cache-Control", isArt ? "private, max-age=86400" : "no-cache");
        if (request.headers["if-none-match"] === tag) {
            response.writeHead(304).end();
            return;
        }
        response.writeHead(200, {
            "Content-Type": TYPES[path.extname(file)] ?? "application/octet-stream",
            "Content-Length": stat.size,
        });
        if (request.method === "HEAD") {
            response.end();
            return;
        }
        await pipeline(fs.createReadStream(file), response).catch(() => {
            // The browser left before the end of the file.
        });
    }

    private fileIn(pathname: string, isArt: boolean): string | null {
        const folder = path.resolve(isArt ? this.folders.art : this.folders.web);
        let relative: string;
        try {
            relative = decodeURIComponent(isArt ? pathname.slice("/art/".length) : pathname.slice(1));
        } catch {
            return null;
        }
        const file = path.resolve(folder, relative === "" ? "index.html" : relative);
        return file.startsWith(folder + path.sep) ? file : null;
    }
}
