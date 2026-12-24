// Draws the characters and icons with the pictures taken from the client, which only some computers have. Without them
// the places of the pictures stay empty.
const Art = (() => {
    const DATA = "/art/data";
    const places = {};
    let icons;
    let opened = null;
    const drawn = new Map();

    function open() {
        opened ??= new Promise((done, failed) => {
            const script = document.createElement("script");
            script.src = "/art/client-art.js";
            script.onload = done;
            script.onerror = () => failed(new Error("그림을 읽지 못했습니다"));
            document.head.append(script);
        }).then(() => {
            const receive = ClientArt.catalog;
            ClientArt.catalog = (data) => {
                icons = data.icons;
                for (const [part, entries] of Object.entries(data.parts)) {
                    places[part] = new Map(entries.map((entry, index) => [entry.id, index]));
                }
                receive(data);
            };
            return ClientArt.open(DATA);
        });
        return opened;
    }

    async function characterOf(look) {
        await opened;
        const key = JSON.stringify(look);
        if (!drawn.has(key)) {
            drawn.set(key, ClientArt.character(look));
        }
        return drawn.get(key);
    }

    function contextOf(canvas, width, height, scale, x, y) {
        const ratio = Math.max(1, Math.round(devicePixelRatio));
        canvas.width = width * ratio;
        canvas.height = height * ratio;
        const context = canvas.getContext("2d");
        context.imageSmoothingEnabled = false;
        context.setTransform(scale * ratio, 0, 0, scale * ratio, Math.round(x) * ratio, Math.round(y) * ratio);
        return context;
    }

    async function face(canvas, look) {
        if (opened === null) {
            return;
        }
        const player = (await characterOf(look)).play("stand1");
        player.paint(contextOf(canvas, 40, 40, 1, 22, 68));
        canvas.classList.add("drawn");
    }

    /** The first swing, stab or shot that leaves a trail is one its weapon is made for. */
    function attackOf(character) {
        const attacks = character.actions().filter((name) => /^(swing|stab|shoot)/.test(name));
        return attacks.find((name) => character.trail(name)) ?? attacks[0] ?? "alert";
    }

    /** Plays a pose until the canvas leaves the page or another pose starts on it. */
    async function stage(canvas, look, pose) {
        if (opened === null) {
            return;
        }
        const character = await characterOf(look);
        const player = character.play(pose === "attack" ? attackOf(character) : character.action(pose));
        canvas.playing = player;
        let last;
        const tick = (now) => {
            if (!canvas.isConnected || canvas.playing !== player) {
                return;
            }
            const { clientWidth: width, clientHeight: height } = canvas;
            player.advance(Math.min(now - (last ?? now), 100));
            last = now;
            player.paint(contextOf(canvas, width, height, 2, width / 2 + 6, height - 34));
            canvas.classList.add("drawn");
            requestAnimationFrame(tick);
        };
        requestAnimationFrame(tick);
    }

    async function icon(node, itemId) {
        if (opened === null) {
            return;
        }
        await opened;
        const part = Object.keys(places).find((name) => places[name].has(itemId));
        if (part === undefined) {
            return;
        }
        const { size, row } = icons;
        const index = places[part].get(itemId);
        node.style.backgroundImage = `url(${DATA}/icons/${part}.png)`;
        node.style.backgroundPosition = `${-(index % row) * size}px ${-Math.floor(index / row) * size}px`;
    }

    return { open, face, stage, icon };
})();
