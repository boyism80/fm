import http from "node:http";
import { fileURLToPath } from "node:url";
import { AppConfiguration } from "@fm/shared/config/app-configuration";
import { InternalContext } from "@fm/shared/context/internal-context";
import { DailyLogFile } from "@fm/shared/log-file";
import { AccountRepository } from "@fm/shared/repos/account-repository";
import { CashShopRepository } from "@fm/shared/repos/cash-shop-repository";
import { ClaimRepository } from "@fm/shared/repos/claim-repository";
import { CharacterRepository } from "@fm/shared/repos/character-repository";
import { ParcelRepository } from "@fm/shared/repos/parcel-repository";
import { PlayerNpcRepository } from "@fm/shared/repos/player-npc-repository";
import { SessionRepository } from "@fm/shared/repos/session-repository";
import { UnifiedRepository } from "@fm/shared/repos/unified-repository";
import { DistributedLock } from "@fm/shared/system/distributed-lock";
import { Actions } from "./actions";
import { Characters } from "./characters";
import { loadAdminConfig } from "./config";
import { GameData } from "./game-data";
import { Internal } from "./internal";
import { Operators } from "./operators";
import { Reads } from "./reads";
import { Site } from "./site";
import { UniqueIds } from "./unique-id";
import { Worlds } from "./worlds";

const pathOf = (relative: string) => fileURLToPath(new URL(relative, import.meta.url));

async function main() {
    new DailyLogFile("admin").captureConsole();
    const config = loadAdminConfig(process.env.FM_ADMIN_CONFIG ?? pathOf("../config.yaml"));
    const gameData = new GameData(config.data.resources.wz_root);
    await gameData.load();

    const ctx = new InternalContext(new AppConfiguration(config.data));
    const internal = new Internal(config.internalAddress);
    const accounts = new AccountRepository(ctx);
    const unified = new UnifiedRepository(ctx);
    const playerNpcs = new PlayerNpcRepository(ctx);
    const claims = new ClaimRepository(ctx);
    const uniqueIds = new UniqueIds();
    const worlds = new Worlds(ctx, config.data);
    const sessions = new SessionRepository(ctx, new CharacterRepository(ctx), new DistributedLock());
    const characters = new Characters(ctx, sessions, gameData, worlds.ids);
    const reads = new Reads(
        ctx,
        worlds,
        characters,
        gameData,
        internal,
        uniqueIds,
        new CashShopRepository(ctx),
        new ParcelRepository(ctx),
        playerNpcs,
        claims,
    );
    const actions = new Actions(
        internal,
        worlds,
        characters,
        reads,
        gameData,
        uniqueIds,
        accounts,
        unified,
        playerNpcs,
        claims,
    );
    const site = new Site(new Operators(ctx, accounts, unified), reads, actions, {
        web: pathOf("../web"),
        art: config.artFolder,
        icon: pathOf("../../../resources/fm.ico"),
    });

    const server = http.createServer((request, response) => site.answer(request, response));
    server.listen(config.port, config.host, () => {
        console.log(`fm admin tool listening on http://${config.host}:${config.port}`);
    });

    async function shutdown() {
        setTimeout(() => process.exit(1), 10_000).unref();
        server.close();
        server.closeAllConnections();
        internal.client.close();
        await ctx.close().catch(() => {});
        process.exit(0);
    }

    process.on("SIGINT", shutdown);
    process.on("SIGTERM", shutdown);
}

main().catch((err: unknown) => {
    console.error("[startup] fatal:", err);
    process.exit(1);
});
