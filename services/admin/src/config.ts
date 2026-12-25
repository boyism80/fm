import fs from "node:fs";
import path from "node:path";
import yaml from "js-yaml";
import { loadConfig } from "@fm/shared/config";
import type { InternalConfig } from "@fm/shared/types/internal-config";

export type AdminConfig = {
    host: string;
    port: number;
    internalAddress: string;
    artFolder: string;
    data: InternalConfig;
};

type RawAdminConfig = Partial<{
    host: string;
    port: number;
    internal_config: string;
    internal: { host: string; port: number };
    art_folder: string;
}>;

export function loadAdminConfig(configPath: string): AdminConfig {
    const raw = (yaml.load(fs.readFileSync(configPath, "utf8")) ?? {}) as RawAdminConfig;
    const folder = path.dirname(configPath);
    if (!raw.internal || !raw.internal_config) {
        throw new Error(`${configPath}: internal and internal_config are required`);
    }
    return {
        host: raw.host ?? "127.0.0.1",
        port: raw.port ?? 8091,
        internalAddress: `${raw.internal.host}:${raw.internal.port}`,
        artFolder: path.resolve(folder, raw.art_folder ?? "../../resources/art"),
        data: loadConfig(path.resolve(folder, raw.internal_config)),
    };
}
