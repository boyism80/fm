const Avatar = (() => {
    const SKIN_BODY = 2000;
    const SKIN_HEAD = 12000;
    const DEFAULT_COAT = [1040036, 1041046];
    const DEFAULT_PANTS = [1060026, 1061039];
    const INVISIBLE = new Set([1002186, 1032024, 1072153, 1082102, 1102039]);
    const INVISIBLE_WEAPONS = new Set([1702099, 1702190]);
    const HAIR_UNDER_CAP = "H4H5";
    const WEAPONLESS_ACTIONS = new Set(["sanctuary", "showdown", "airstrike", "blade"]);
    const GHOST_HEADS = {
        ghostwalk: "walk1",
        ghoststand: "stand1",
        ghostjump: "jump",
        ghostproneStab: "proneStab",
        ghostfly: "fly",
        ghostladder: "ladder",
        ghostrope: "rope",
        ghostsit: "sit",
    };
    const HEAD_PARTS = ["hair", "cap", "eyeAccessory", "earring"];
    const NORMAL_SPEED = 6;
    const STILL_ACTIONS = new Set([
        "stand1",
        "stand2",
        "alert",
        "prone",
        "fly",
        "jump",
        "ladder",
        "rope",
        "dead",
        "sit",
        "tired",
        "ladder2",
        "rope2",
    ]);
    // The client puts the items on in this order, which decides between pieces at the same depth.
    const WORN_PARTS = [...HEAD_PARTS, "coat", "pants", "shoes", "glove", "cape", "shield", "weapon"];

    // The actions a mount has pictures for (ActionMan_LoadMountParts, 0x41146D). In any other it stands.
    const MOUNT_ACTIONS = ["walk1", "walk2", "stand1", "stand2", "tired", "jump", "prone", "fly"];
    const CLIMBING = ["ladder", "rope"];
    const SKILL_MOUNT_ACTIONS = ["alert2", "alert3", "fireburner", "coolingeffect", "cannon", "torpedo"];
    const SKILL_MOUNT_KIND = 193;
    const BARE_HANDS = "barehands";
    const CHAIR_ON_BROW = 1;
    // Avatar_InitLayers, 0x441EFB. The depth of a chair counts from the same zero.
    const LAYERS = { behindFace: 0, face: 1, overFace: 2 };

    const FOLDER = "/art";
    let catalog = null;
    const pictures = new Map();
    const cashItems = new Set();

    async function dataOf(name) {
        const response = await fetch(`${FOLDER}/${name}.json`);
        if (!response.ok) throw new Error(`${name} 자료를 읽지 못했습니다`);
        return response.json();
    }

    function imageOf(name) {
        return new Promise((done, failed) => {
            const image = new Image();
            image.onload = () => done(image);
            image.onerror = () => failed(new Error(`${name} 그림을 읽지 못했습니다`));
            image.src = `${FOLDER}/${name}.png`;
        });
    }

    async function open() {
        catalog = await dataOf("catalog");
        for (const entries of Object.values(catalog.parts)) {
            for (const entry of entries) if (entry.cash) cashItems.add(entry.id);
        }
        catalog.actionByName = Object.fromEntries(catalog.actions.map((action) => [action.name, action]));
        return catalog;
    }

    function picturesOf(name) {
        if (!pictures.has(name)) {
            const loaded = Promise.all([dataOf(name), imageOf(name)]).then(([data, image]) => ({ image, ...data }));
            pictures.set(name, loaded);
        }
        return pictures.get(name);
    }

    const item = async (id) => ({ id, ...(await picturesOf(`items/${id}`)) });

    const pairs = (text) => text.match(/../g) ?? [];

    /** Canvas_GetDepth, 0x642B39 */
    function depthOf(piece) {
        if (typeof piece.z === "number") return piece.z;
        return catalog.depths[piece.z] ?? Number.MIN_SAFE_INTEGER;
    }

    class Compositor {
        sprites = [];
        groups = [];

        /** Compositor_InsertCanvas, 0x402442 */
        insert(item, index, slots) {
            const piece = item.pieces[index];
            const depth = depthOf(piece);
            if (depth === catalog.depths.face) return;

            const covered = pairs(catalog.slots[piece.z] ?? "");
            const group = { anchors: new Map(Object.entries(piece.m ?? {}).map(([name, at]) => [name, [...at]])) };
            const sprite = {
                item,
                depth,
                group,
                x: -piece.o[0],
                y: -piece.o[1],
                place: item.sprites[piece.s],
                covers: pairs(slots.covers).filter((slot) => covered.includes(slot)),
                rank: Math.max(...pairs(slots.owns).map((slot) => catalog.depths[slot])),
                visible: true,
            };
            const next = this.sprites.findIndex((other) => other.depth > depth);
            this.sprites.splice(next < 0 ? this.sprites.length : next, 0, sprite);

            this.groups.push(group);
            // The group found stays in place and the other moves to it, but the body never moves.
            let moved = group;
            for (let kept = this.sharing(moved); kept; kept = this.sharing(moved)) {
                if (moved === this.groups[0]) [kept, moved] = [moved, kept];
                this.merge(kept, moved);
                moved = kept;
            }
        }

        /** Compositor_FindSharingGroup, 0x40197D */
        sharing(group) {
            return this.groups.find(
                (other) => other !== group && [...other.anchors.keys()].some((name) => group.anchors.has(name)),
            );
        }

        /** Compositor_MergeGroups, 0x401A17 */
        merge(kept, moved) {
            const shared = [...moved.anchors].filter(([name]) => kept.anchors.has(name));
            const mean = (group, axis) =>
                Math.trunc(shared.reduce((sum, [name]) => sum + group.anchors.get(name)[axis], 0) / shared.length);
            const x = mean(kept, 0) - mean(moved, 0);
            const y = mean(kept, 1) - mean(moved, 1);
            for (const [name, at] of moved.anchors) {
                if (!kept.anchors.has(name)) kept.anchors.set(name, [at[0] + x, at[1] + y]);
            }
            for (const sprite of this.sprites) {
                if (sprite.group !== moved) continue;
                sprite.x += x;
                sprite.y += y;
                sprite.group = kept;
            }
            this.groups.splice(this.groups.indexOf(moved), 1);
        }

        /** Compositor_PickVisibleSprites, 0x401C74: of the pieces that cover the same slot, the item in front stays. */
        pickVisible(hiddenSlots) {
            const owners = new Map(pairs(hiddenSlots).map((slot) => [slot, null]));
            for (const sprite of this.sprites) {
                for (const slot of sprite.covers) {
                    if (!owners.has(slot)) {
                        owners.set(slot, sprite);
                        continue;
                    }
                    const owner = owners.get(slot);
                    if (!owner || owner.rank > sprite.rank) {
                        sprite.visible = false;
                        break;
                    }
                    if (owner.rank < sprite.rank) {
                        owner.visible = false;
                        owners.set(slot, sprite);
                    }
                }
            }
        }

        /** Compositor_Draw, 0x401DE9: the pictures up to a depth, those from it on, and the anchors of the frame. */
        split(depth) {
            const shown = this.sprites.filter((sprite) => sprite.visible);
            // Pieces without a common anchor stay in groups of their own, and any of them may hold the anchor.
            const anchor = (name) => this.groups.find(({ anchors }) => anchors.has(name))?.anchors.get(name) ?? [0, 0];
            return {
                behind: shown.filter((sprite) => sprite.depth < depth),
                front: shown.filter((sprite) => sprite.depth >= depth),
                brow: anchor("brow"),
                navel: anchor("navel"),
                muzzle: anchor("muzzle"),
            };
        }
    }

    /** Weapon_GetType, 0x44CE46 */
    const weaponKind = (id) => Math.trunc(id / 10000) % 100;

    /** ActionMan_LoadCharacterAction, 0x4070DF: what is really drawn of the items worn. */
    function drawnItems(look, actionName) {
        const worn = {};
        for (const part of WORN_PARTS) worn[part] = look[part] || 0;
        if (actionName === "dead" || look.ghost) {
            for (const part of WORN_PARTS) if (!HEAD_PARTS.includes(part)) worn[part] = 0;
        } else {
            const gender = look.gender ? 1 : 0;
            if (look.longcoat) {
                if (worn.pants && !cashItems.has(look.longcoat) && cashItems.has(worn.pants)) {
                    worn.coat = 0;
                } else {
                    worn.coat = look.longcoat;
                    worn.pants = 0;
                }
            }
            worn.coat ||= DEFAULT_COAT[gender];
            if (worn.coat !== look.longcoat) worn.pants ||= DEFAULT_PANTS[gender];
        }
        for (const part of WORN_PARTS) if (INVISIBLE.has(worn[part])) worn[part] = 0;
        if (INVISIBLE_WEAPONS.has(look.cashWeapon) || WEAPONLESS_ACTIONS.has(actionName)) worn.weapon = 0;
        if (actionName === "handgun" || look.mount) {
            worn.weapon = 0;
            worn.shield = 0;
        }
        return worn;
    }

    const isBody = (item) => Math.trunc(item.id / 1000) === SKIN_BODY / 1000;

    /** ActionMan_LoadItemFrames, 0x410735 */
    function frameOf(item, actions, action, index) {
        const step = action.steps[index];
        if (!action.borrowed) return actions[action.name]?.[step.frame];
        // An item may bring its own pictures for a borrowed action; those of the body are something else.
        const own = !isBody(item) && actions[action.name];
        const frame = own ? own[index] : actions[step.action]?.[step.frame];
        // The client copies the frame to a new list, where a link leads nowhere.
        return frame?.l ? undefined : frame;
    }

    function spriteOf(source, index) {
        const { s, o } = source.pieces[index];
        return { item: source, place: source.sprites[s], x: -o[0], y: -o[1] };
    }

    function cellAt(cells, time) {
        let from = time;
        if (from < 0) return null;
        for (const cell of cells) {
            if (from < cell.d) {
                const [start, end] = cell.a ?? [255, 255];
                return { piece: cell.p, alpha: (start + ((end - start) * from) / cell.d) / 255 };
            }
            from -= cell.d;
        }
        return null;
    }

    const lengthOf = (cells) => cells.reduce((sum, cell) => sum + cell.d, 0);

    class Character {
        constructor(look, parts, extras = {}) {
            this.look = look;
            this.parts = parts;
            this.extras = extras;
            this.composed = new Map();
        }

        frame(actionName, index) {
            const key = `${actionName}/${index}`;
            if (!this.composed.has(key)) this.composed.set(key, this.compose(actionName, index));
            return this.composed.get(key);
        }

        /** ActionMan_LoadCharacterParts, 0x410559 */
        compose(actionName, index) {
            const { look, parts } = this;
            const skin = look.skin ?? 0;
            const action = catalog.actionByName[actionName];
            const wornAction = catalog.actionByName[actionName === "dead" ? "jump" : actionName];
            const headAction = catalog.actionByName[GHOST_HEADS[actionName] ?? wornAction.name];
            const compositor = new Compositor();
            const put = (item, actions, itemAction, slots = item) => {
                const frame = actions && itemAction.steps[index] && frameOf(item, actions, itemAction, index);
                if (!frame) return;
                const named = { owns: slots.islot, covers: slots.vslot };
                for (const piece of frame.p ?? []) compositor.insert(item, piece, named);
                const shade = frame.k?.[skin];
                if (shade !== undefined) compositor.insert(item, shade, named);
            };

            put(parts.get(SKIN_BODY + skin), parts.get(SKIN_BODY + skin).actions, action);
            put(parts.get(SKIN_HEAD + skin), parts.get(SKIN_HEAD + skin).actions, headAction);
            const worn = drawnItems(look, actionName);
            for (const part of WORN_PARTS) {
                const item = parts.get(worn[part]);
                if (!item) continue;
                const cover = part === "weapon" && parts.get(look.cashWeapon);
                if (cover) put(cover, cover.kinds?.[weaponKind(item.id)], headAction, item);
                else put(item, item.actions, headAction);
            }
            compositor.pickVisible(worn.cap ? "" : HAIR_UNDER_CAP);
            return compositor.split(catalog.depths.face);
        }

        mountFrame(actionName, index) {
            const key = `mount/${actionName}/${index}`;
            if (!this.composed.has(key)) {
                const { mount, saddle } = this.extras;
                const compositor = new Compositor();
                const put = (item, actions) => {
                    const slots = { owns: item.islot, covers: item.vslot };
                    for (const piece of actions?.[actionName]?.[index]?.p ?? []) compositor.insert(item, piece, slots);
                };
                put(mount, mount.actions);
                if (saddle && !isSkillMount(mount)) put(saddle, saddle.kinds?.[mount.id]);
                compositor.pickVisible("");
                this.composed.set(key, compositor.split(catalog.depths.characterStart));
            }
            return this.composed.get(key);
        }

        /** ActionMan_LoadFaceLook, 0x407322 */
        face(emotion, index) {
            const face = this.parts.get(this.look.face);
            const frame = face?.faces[emotion]?.[index];
            if (!frame) return [];
            const placed = (item, piece) => {
                const sprite = spriteOf(item, piece);
                const { m } = item.pieces[piece];
                const brow = m?.brow ?? [0, 0];
                return {
                    ...sprite,
                    x: sprite.x - brow[0],
                    y: sprite.y - brow[1],
                    depth: depthOf(item.pieces[piece]),
                };
            };
            const out = frame.p < 0 ? [] : [placed(face, frame.p)];
            const accessory = this.parts.get(this.look.faceAccessory);
            if (!accessory) return out;
            const worn = accessory.faces[emotion];
            if (!worn) return [];
            const piece = worn[index]?.p >= 0 ? worn[index].p : worn[index]?.k?.[this.look.skin ?? 0];
            if (piece !== undefined) out.push(placed(accessory, piece));
            return out.sort((a, b) => a.depth - b.depth);
        }

        faceFrames(emotion) {
            return this.parts.get(this.look.face)?.faces[emotion] ?? [];
        }

        rides(actionName) {
            return !!this.extras.mount && actionName !== "dead";
        }

        /** What really plays for a pose or an action (Avatar_MoveActionToAction, 0x443910). */
        action(name) {
            const { morph } = this.extras;
            if (morph) return !morph.superman && ["alert", "sit"].includes(name) ? "stand" : name;
            if (name !== "stand" && name !== "walk") return name;
            const weapon = this.parts.get(this.look.weapon);
            return `${name}${(name === "walk" ? weapon?.walk : weapon?.stand) || 1}`;
        }

        actions() {
            const { morph } = this.extras;
            if (morph) return Object.keys(morph.actions).filter((name) => this.action(name) === name);
            // On a mount most actions only make it stand.
            const own = (name) => !this.rides(name) || mountAction(this.extras.mount, name) === name;
            return Object.keys(catalog.actionByName).filter((name) => own(name) && this.can(name));
        }

        can(actionName) {
            if (!this.steps(actionName).length) return false;
            if (this.extras.morph || this.rides(actionName)) return true;
            const { behind, front } = this.frame(actionName, 0);
            return behind.length + front.length > 0;
        }

        steps(actionName) {
            const { morph, mount } = this.extras;
            if (morph) return (morph.actions[actionName] ?? []).map((cell) => ({ delay: cell.d }));
            if (this.rides(actionName)) {
                return (mount.actions[mountAction(mount, actionName)] ?? []).map((frame) => ({ delay: frame.d ?? 0 }));
            }
            return catalog.actionByName[actionName]?.steps ?? [];
        }

        pace(actionName) {
            const { morph } = this.extras;
            if (morph && (!morph.superman || ["walk", "stand"].includes(actionName))) return null;
            return pace(actionName);
        }

        /** Avatar_PrepareActionLayer, 0x4454A9 */
        paced(delay, actionName, speed) {
            switch (this.pace(actionName)) {
                case "walk":
                    return (100 * delay) / speed.walk;
                case "attack":
                    return (delay * (speed.attack + 10)) / 16;
                default:
                    return delay;
            }
        }

        masteryLevels() {
            return this.extras.trails?.levels.length ?? 0;
        }

        /** The trail the weapon leaves in an action (AfterImage_MakePath, 0x793442). */
        trail(actionName) {
            const { trails, morph, mount } = this.extras;
            if (!trails || morph || mount) return [];
            const level = Math.min(this.look.mastery ?? 0, this.masteryLevels() - 1);
            return trails.levels[level][actionName] ?? [];
        }

        /**
         * Everything a frame shows, from back to front, as groups of pictures that share a matrix.
         * The feet are at 0, 0. Avatar_Update, 0x443CDA, moves, turns and flips the character as a whole.
         */
        scene(
            actionName,
            index,
            { facingRight = false, emotion = "blink", emotionFrame = 0, chairTime = 0, trailTimes = [] } = {},
        ) {
            const { morph, chair } = this.extras;
            const feet = new DOMMatrix().scale(facingRight ? -1 : 1, 1);
            if (morph) return [{ sprites: [spriteOf(morph, morph.actions[actionName][index].p)], matrix: feet }];

            const riding = this.rides(actionName);
            // A tired mount carries a character that stands; "tired" has no frames of its own.
            const step = riding
                ? catalog.actionByName[actionName === "tired" ? "stand1" : actionName].steps[0]
                : catalog.actionByName[actionName].steps[index];
            const drawn = riding
                ? this.frame(CLIMBING.includes(actionName) ? "rope" : "sit", 0)
                : this.frame(actionName, index);
            const body = feet.translate(step.move[0], step.move[1]);
            const ridden = riding && this.mountFrame(mountAction(this.extras.mount, actionName), index);
            if (ridden) body.translateSelf(ridden.navel[0] - drawn.navel[0], ridden.navel[1] - drawn.navel[1]);
            body.rotateSelf(step.rotate ?? 0).scaleSelf(step.flip ? -1 : 1, 1);

            const groups = [
                { depth: LAYERS.behindFace, sprites: drawn.behind, matrix: body },
                { depth: LAYERS.overFace, sprites: drawn.front, matrix: body },
            ];
            if (step.face) {
                const matrix = body.translate(...drawn.brow);
                groups.push({ depth: LAYERS.face, sprites: this.face(emotion, emotionFrame), matrix });
            }
            if (ridden) {
                groups.push({ depth: LAYERS.behindFace - 1, sprites: ridden.behind, matrix: feet });
                groups.push({ depth: LAYERS.overFace + 1, sprites: ridden.front, matrix: feet });
            }
            // A layer made later lies on top of others at the same depth, so the chair comes last.
            if (chair?.cells.length && actionName === "sit") {
                const cell = cellAt(chair.cells, chairTime % Math.max(lengthOf(chair.cells), 1));
                const matrix = feet.translate(...(chair.pos === CHAIR_ON_BROW ? drawn.brow : [0, 0]));
                if (chair.fixed && facingRight) matrix.scaleSelf(-1, 1);
                if (cell)
                    groups.push({ depth: chair.z, sprites: [spriteOf(chair, cell.piece)], matrix, alpha: cell.alpha });
            }
            groups.sort((a, b) => a.depth - b.depth);

            const trail = this.trail(actionName);
            for (const time of trailTimes) {
                const cell = cellAt(trail, time);
                if (!cell) continue;
                const matrix = actionName === "shot" ? feet.translate(...drawn.muzzle) : feet;
                groups.push({ sprites: [spriteOf(this.extras.trails, cell.piece)], matrix, alpha: cell.alpha });
            }
            return groups;
        }

        attackSpeed() {
            return this.parts.get(this.look.weapon)?.speed || NORMAL_SPEED;
        }

        play(actionName, options) {
            return new Player(this, actionName, options);
        }
    }

    const isSkillMount = (mount) => Math.trunc(mount.id / 10000) === SKILL_MOUNT_KIND;

    /** ActionMan_LoadMountParts, 0x41146D */
    function mountAction(mount, actionName) {
        const own = isSkillMount(mount) ? SKILL_MOUNT_ACTIONS : CLIMBING;
        return MOUNT_ACTIONS.includes(actionName) || own.includes(actionName) ? actionName : "stand1";
    }

    function pace(actionName) {
        if (actionName === "walk1" || actionName === "walk2") return "walk";
        return STILL_ACTIONS.has(actionName) || actionName.startsWith("ghost") ? null : "attack";
    }

    /** Avatar_ScheduleBlink, 0x44547A */
    const untilBlink = () => 2000 + Math.random() * 3000;

    class Player {
        constructor(character, actionName, { emotion = "blink", speed = { walk: 100, attack: NORMAL_SPEED } } = {}) {
            this.character = character;
            this.actionName = actionName;
            this.steps = character.steps(actionName);
            this.emotion = emotion;
            this.speed = speed;
            this.index = 0;
            this.waited = 0;
            this.repeated = false;
            this.chairTime = 0;
            this.emotionFrame = 0;
            this.emotionWaited = 0;
            this.rest = untilBlink();
        }

        paced(delay) {
            return this.character.paced(delay, this.actionName, this.speed);
        }

        get delay() {
            return this.paced(this.steps[this.index].delay);
        }

        show(index) {
            this.index = (index + this.steps.length) % this.steps.length;
            this.waited = 0;
            this.repeated = false;
        }

        advance(milliseconds) {
            this.waited += milliseconds;
            while (this.waited >= this.delay) {
                this.waited -= Math.max(this.delay, 1);
                this.index = (this.index + 1) % this.steps.length;
                if (this.index === 0) this.repeated = true;
            }
            this.chairTime += milliseconds;
            this.advanceFace(milliseconds);
        }

        advanceFace(milliseconds) {
            const frames = this.character.faceFrames(this.emotion);
            if (frames.length < 2) return;
            this.emotionWaited += milliseconds;
            for (;;) {
                // At rest the eyes stay open on the first frame until the next blink.
                const resting = this.emotion === "blink" && this.emotionFrame === 0;
                const delay = Math.max(resting ? this.rest : frames[this.emotionFrame].d, 1);
                if (this.emotionWaited < delay) return;
                this.emotionWaited -= delay;
                this.emotionFrame = (this.emotionFrame + 1) % frames.length;
                if (this.emotionFrame === 0) this.rest = untilBlink();
            }
        }

        trailTimes() {
            const { hit = 0 } = catalog.actionByName[this.actionName] ?? {};
            const total = (steps) => this.paced(steps.reduce((sum, step) => sum + step.delay, 0));
            const time = total(this.steps.slice(0, this.index)) + this.waited - this.paced(hit);
            return this.repeated ? [time + total(this.steps), time] : [time];
        }

        scene(facingRight) {
            const { actionName, index, emotion, emotionFrame, chairTime } = this;
            const trailTimes = this.trailTimes();
            return this.character.scene(actionName, index, {
                facingRight,
                emotion,
                emotionFrame,
                chairTime,
                trailTimes,
            });
        }

        paint(context, { facingRight = false } = {}) {
            for (const { sprites, matrix, alpha = 1 } of this.scene(facingRight)) {
                context.save();
                context.globalAlpha *= alpha;
                context.transform(matrix.a, matrix.b, matrix.c, matrix.d, matrix.e, matrix.f);
                for (const { item, place, x, y } of sprites) {
                    const [left, top, width, height] = place;
                    context.drawImage(item.image, left, top, width, height, x, y, width, height);
                }
                context.restore();
            }
        }

        bounds({ facingRight = false } = {}) {
            const box = [0, 0, 0, 0];
            for (const { sprites, matrix } of this.scene(facingRight)) {
                for (const { x, y, place } of sprites) {
                    for (const [right, bottom] of [
                        [0, 0],
                        [1, 0],
                        [0, 1],
                        [1, 1],
                    ]) {
                        const corner = new DOMPoint(x + right * place[2], y + bottom * place[3]);
                        const at = matrix.transformPoint(corner);
                        box[0] = Math.min(box[0], Math.floor(at.x));
                        box[1] = Math.min(box[1], Math.floor(at.y));
                        box[2] = Math.max(box[2], Math.ceil(at.x));
                        box[3] = Math.max(box[3], Math.ceil(at.y));
                    }
                }
            }
            return box;
        }
    }

    /** Loads the morph, or the mount, or the chair of a look: the client never shows two of them at once. */
    async function extrasOf(look, weapon) {
        if (look.morph) return { morph: await picturesOf(`morphs/${look.morph}`) };
        if (look.mount) {
            const [mount, saddle] = await Promise.all([item(look.mount), look.saddle && item(look.saddle)]);
            return { mount, saddle };
        }
        const kind = weapon ? weapon.afterimage : BARE_HANDS;
        const [chair, trails] = await Promise.all([
            look.chair && picturesOf(`chairs/${look.chair}`),
            catalog.afterimages[kind] && picturesOf(`afterimages/${kind}`),
        ]);
        return { chair, trails };
    }

    async function character(look) {
        const skin = look.skin ?? 0;
        const gender = look.gender ? 1 : 0;
        const wanted = new Set([SKIN_BODY + skin, SKIN_HEAD + skin, DEFAULT_COAT[gender], DEFAULT_PANTS[gender]]);
        for (const part of [...WORN_PARTS, "longcoat", "cashWeapon", "face", "faceAccessory"]) {
            if (look[part]) wanted.add(look[part]);
        }
        const loaded = await Promise.all([...wanted].map(item));
        const parts = new Map(loaded.map((one) => [one.id, one]));
        return new Character(look, parts, await extrasOf(look, parts.get(look.weapon)));
    }

    return { open, character, pace };
})();
