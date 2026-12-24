import fs from "node:fs/promises";
import path from "node:path";

const ENTITIES: Record<string, string> = { amp: "&", lt: "<", gt: ">", quot: '"', apos: "'" };
const DEFAULT_SLOT_MAX = 100;
const MAX_FOUND = 20;
const ITEM_FOLDERS: Record<number, string> = { 2: "Consume", 3: "Install", 4: "Etc", 5: "Cash" };
const ETC_FOLDERS = ["Etc", "Special"];

// maple/constant/constant_pet.go
const PET_SKILLS: [string, number][] = [
    ["pickupItem", 0x01],
    ["longRange", 0x02],
    ["sweepForDrop", 0x04],
    ["pickupAll", 0x10],
    ["consumeHP", 0x20],
    ["consumeMP", 0x40],
];

export type ItemInfo = {
    itemId: number;
    name: string;
    inventoryType: number;
    isCash: boolean;
    isPet: boolean;
    oneOfAKind: boolean;
    slotMax: number;
    enhanceChance: number;
    lifeDays: number;
    limitedLife: number;
    petSkills: number;
};

export type Commodity = {
    sn: number;
    itemId: number;
    name: string;
    count: number;
    price: number;
    periodDays: number;
    gender: number;
};

const unescape = (text: string) =>
    text
        .replace(/&(amp|lt|gt|quot|apos);/g, (_, name: string) => ENTITIES[name] ?? "")
        .replace(/&#(\d+);/g, (_, code: string) => String.fromCodePoint(Number(code)));

/** Reads the texts under each numbered node of a String.wz file. The first one of a name counts. */
function textsOf(xml: string, names: string[]): Map<number, Record<string, string>> {
    const found = new Map<number, Record<string, string>>();
    let id = -1;
    for (const match of xml.matchAll(/<imgdir name="(\d+)">|<string name="(\w+)" value="([^"]*)"/g)) {
        if (match[1] !== undefined) {
            id = Number(match[1]);
            continue;
        }
        const name = match[2] ?? "";
        if (id < 0 || !names.includes(name)) {
            continue;
        }
        const texts = found.get(id) ?? {};
        texts[name] ??= unescape(match[3] ?? "");
        found.set(id, texts);
    }
    return found;
}

/** Names and item limits from the game's data files. */
export class GameData {
    private readonly items = new Map<number, string>();
    private readonly maps = new Map<number, string>();
    private readonly skills = new Map<number, string>();
    private readonly quests = new Map<number, string>();
    private readonly commodities: Commodity[] = [];
    private readonly equipmentFiles = new Map<number, string>();

    constructor(private readonly root: string) {}

    async load(): Promise<void> {
        const read = (...parts: string[]) => fs.readFile(path.join(this.root, ...parts), "utf8");
        const named = async (target: Map<number, string>, ...parts: string[]) => {
            for (const [id, texts] of textsOf(await read(...parts), ["name"])) {
                target.set(id, texts.name ?? "");
            }
        };
        await Promise.all([
            ...["Eqp", "Consume", "Ins", "Etc", "Cash", "Pet"].map((file) =>
                named(this.items, "String.wz", `${file}.img.xml`),
            ),
            named(this.skills, "String.wz", "Skill.img.xml"),
            named(this.quests, "Quest.wz", "QuestInfo.img.xml"),
            read("String.wz", "Map.img.xml").then((xml) => {
                for (const [id, texts] of textsOf(xml, ["mapName"])) {
                    this.maps.set(id, texts.mapName ?? "");
                }
            }),
            this.listEquipment(),
        ]);
        this.readCommodities(await read("Etc.wz", "Commodity.img.xml"));
    }

    itemName(itemId: number): string {
        return this.items.get(itemId) ?? `아이템 ${itemId}`;
    }

    mapName(mapId: number): string {
        return this.maps.get(mapId) ?? `맵 ${mapId}`;
    }

    skillName(skillId: number): string {
        return this.skills.get(skillId) ?? `스킬 ${skillId}`;
    }

    questName(questId: number): string {
        return this.quests.get(questId) ?? `퀘스트 ${questId}`;
    }

    /** Items by number or by a part of the name, those with exactly that name first. */
    findItems(text: string): { itemId: number; name: string }[] {
        const wanted = text.trim().toLowerCase();
        if (wanted === "") {
            return [];
        }
        const found = [...this.items]
            .filter(
                ([itemId, name]) =>
                    itemId >= 1_000_000 && (String(itemId) === wanted || name.toLowerCase().includes(wanted)),
            )
            .map(([itemId, name]) => ({ itemId, name }));
        const distance = (name: string) => name.length - wanted.length;
        return found.sort((a, b) => distance(a.name) - distance(b.name) || a.itemId - b.itemId).slice(0, MAX_FOUND);
    }

    findCommodities(text: string): Commodity[] {
        const wanted = text.trim().toLowerCase();
        if (wanted === "") {
            return [];
        }
        return this.commodities
            .filter((one) => String(one.itemId) === wanted || one.name.toLowerCase().includes(wanted))
            .sort((a, b) => a.name.length - b.name.length || a.itemId - b.itemId || a.sn - b.sn)
            .slice(0, MAX_FOUND);
    }

    commodity(sn: number): Commodity | null {
        return this.commodities.find((one) => one.sn === sn) ?? null;
    }

    async itemInfo(itemId: number): Promise<ItemInfo | null> {
        const info = await this.readItemInfo(itemId);
        if (info == null) {
            return null;
        }
        const value = (name: string) => {
            const match = info.match(new RegExp(`<(?:int|short|string) name="${name}" value="(-?\\d+)"`));
            return match == null ? 0 : Number(match[1]);
        };
        const inventoryType = Math.floor(itemId / 1_000_000);
        return {
            itemId,
            name: this.itemName(itemId),
            inventoryType,
            isCash: inventoryType === 5 || value("cash") === 1,
            isPet: Math.floor(itemId / 10_000) === 500,
            oneOfAKind: value("only") === 1,
            slotMax: inventoryType === 1 ? 1 : value("slotMax") || DEFAULT_SLOT_MAX,
            enhanceChance: Math.max(0, value("tuc")),
            lifeDays: value("life"),
            limitedLife: value("limitedLife"),
            petSkills: PET_SKILLS.reduce((skills, [name, bit]) => (value(name) === 1 ? skills | bit : skills), 0),
        };
    }

    private async listEquipment(): Promise<void> {
        const folder = path.join(this.root, "Character.wz");
        for (const entry of await fs.readdir(folder, { withFileTypes: true })) {
            if (!entry.isDirectory()) {
                continue;
            }
            for (const file of await fs.readdir(path.join(folder, entry.name))) {
                const itemId = Number.parseInt(file, 10);
                if (itemId >= 1_000_000) {
                    this.equipmentFiles.set(itemId, path.join(folder, entry.name, file));
                }
            }
        }
    }

    private readCommodities(xml: string): void {
        for (const [, body = ""] of xml.matchAll(/<imgdir name="\d+">([\s\S]*?)<\/imgdir>/g)) {
            const values: Record<string, number> = {};
            for (const [, name = "", value] of body.matchAll(/<int name="(\w+)" value="(-?\d+)"/g)) {
                values[name] = Number(value);
            }
            const itemId = values.ItemId ?? 0;
            const name = this.items.get(itemId);
            // Packages are not items of their own.
            if (name === undefined || values.SN === undefined || itemId < 1_000_000) {
                continue;
            }
            this.commodities.push({
                sn: values.SN,
                itemId,
                name,
                count: Math.max(1, values.Count ?? 1),
                price: values.Price ?? 0,
                periodDays: values.Period ?? 0,
                gender: values.Gender ?? 2,
            });
        }
    }

    private async readItemInfo(itemId: number): Promise<string | null> {
        const inventoryType = Math.floor(itemId / 1_000_000);
        if (inventoryType === 1) {
            const file = this.equipmentFiles.get(itemId);
            return file === undefined ? null : this.infoIn(await fs.readFile(file, "utf8"));
        }
        const itemFolder = path.join(this.root, "Item.wz");
        if (Math.floor(itemId / 10_000) === 500) {
            const xml = await fs.readFile(path.join(itemFolder, "Pet", `${itemId}.img.xml`), "utf8").catch(() => null);
            return xml == null ? null : this.infoIn(xml);
        }
        const folder = ITEM_FOLDERS[inventoryType];
        if (folder === undefined) {
            return null;
        }
        const number = String(itemId).padStart(8, "0");
        for (const name of inventoryType === 4 ? ETC_FOLDERS : [folder]) {
            const file = path.join(itemFolder, name, `${number.slice(0, 4)}.img.xml`);
            const xml = await fs.readFile(file, "utf8").catch(() => null);
            const start = xml?.indexOf(`\n  <imgdir name="${number}">`) ?? -1;
            if (xml == null || start < 0) {
                continue;
            }
            const end = xml.indexOf("\n  </imgdir>", start);
            return this.infoIn(xml.slice(start, end < 0 ? undefined : end));
        }
        return null;
    }

    private infoIn(xml: string): string {
        return xml.match(/\n( *)<imgdir name="info">([\s\S]*?)\n\1<\/imgdir>/)?.[2] ?? "";
    }
}
