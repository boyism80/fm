export type Look = Record<string, number>;
export type Worn = { slot: number; itemId: number };

const CASH_OFFSET = -100;
const PARTS: Record<number, string> = {
    100: "cap",
    101: "faceAccessory",
    102: "eyeAccessory",
    103: "earring",
    104: "coat",
    105: "longcoat",
    106: "pants",
    107: "shoes",
    108: "glove",
    109: "shield",
    110: "cape",
    170: "cashWeapon",
};

function partOf(itemId: number): string | null {
    const kind = Math.floor(itemId / 10_000);
    if (kind >= 130 && kind < 170) {
        return "weapon";
    }
    return PARTS[kind] ?? null;
}

type Body = { gender: number; skin: number; face: number; hair: number };

/** What a character shows: a cash item covers the regular one of its slot, except the weapon, which gives the moves. */
export function lookOf({ gender, skin, face, hair }: Body, worn: Worn[]): Look {
    const shown = new Map<number, number>();
    for (const { slot, itemId } of [...worn].sort((a, b) => b.slot - a.slot)) {
        const isCash = slot < CASH_OFFSET;
        shown.set(isCash && partOf(itemId) !== "cashWeapon" ? slot - CASH_OFFSET : slot, itemId);
    }
    const look: Look = { gender, skin, face, hair };
    for (const itemId of shown.values()) {
        const part = partOf(itemId);
        if (part != null) {
            look[part] = itemId;
        }
    }
    return look;
}
