const LOOKS = `<div class="looks" id="looks">
    <section class="card list-of" aria-label="아이템 목록">
        <div class="filters">
            <input id="search" type="search" placeholder="이름 또는 번호" aria-label="이름 또는 번호" />
            <select id="kind" aria-label="무기 종류"></select>
        </div>
        <nav class="filters" id="parts" aria-label="부위"></nav>
        <div class="filters">
            <label><input id="own-gender" type="checkbox" checked /> 성별에 맞는 것만</label>
            <label><input id="named" type="checkbox" checked /> 이름 있는 것만</label>
            <small class="end" id="count"></small>
        </div>
        <p id="note" class="pad faint" hidden></p>
        <div class="items" id="grid" tabindex="-1"></div>
    </section>

    <section class="card trying" aria-label="캐릭터">
        <div class="scene" id="scene"><canvas id="canvas"></canvas></div>
        <p id="problem" class="pad bad" role="status" hidden></p>
        <div class="control"><h2>재생</h2><div class="row">
            <button id="previous" type="button" class="btn small" aria-label="이전 프레임">◀</button>
            <button id="play" type="button" class="btn small">멈춤</button>
            <button id="next" type="button" class="btn small" aria-label="다음 프레임">▶</button>
            <small id="frame" class="value"></small>
        </div></div>
        <div class="control"><h2>자세</h2><div class="row" id="poses"></div></div>
        <div class="control"><h2>동작</h2><select id="action" aria-label="동작"></select></div>
        <div class="control"><h2>표정</h2><select id="emotion" aria-label="표정"></select></div>
        <div class="control"><h2 id="speed-name">속도</h2><div class="row">
            <input id="speed" type="range" aria-labelledby="speed-name" /><small id="speed-value" class="value"></small>
        </div></div>
        <div class="control"><h2 id="mastery-name">무기 잔상</h2><div class="row">
            <input id="mastery" type="range" aria-labelledby="mastery-name" /><small id="mastery-value" class="value"></small>
        </div></div>
        <div class="control"><h2>성별</h2><div class="row" id="genders"></div></div>
        <div class="control"><h2>피부</h2><div class="row" id="skins"></div></div>
        <div class="control"><h2>머리 색</h2><div class="row" id="hair-colors"></div></div>
        <div class="control"><h2>눈 색</h2><div class="row" id="eye-colors"></div></div>
        <div class="control"><h2>화면</h2><div class="row">
            <button id="turn" type="button" class="btn small">방향 바꾸기</button>
            <select id="zoom" aria-label="확대">
                <option value="1">1배</option>
                <option value="2">2배</option>
                <option value="3">3배</option>
                <option value="4">4배</option>
            </select>
            <select id="backdrop" aria-label="배경">
                <option value="plain">배경 없음</option>
                <option value="checker">체크무늬</option>
                <option value="bright">밝게</option>
            </select>
        </div></div>
        <div class="control"><h2>저장</h2><div class="row">
            <button id="save" type="button" class="btn small">지금 그림</button>
            <button id="save-all" type="button" class="btn small">동작 전체</button>
            <button id="copy" type="button" class="btn small">주소 복사</button>
        </div></div>
        <div class="control"><h2>한 번에</h2><div class="row">
            <button id="random" type="button" class="btn small">무작위</button>
            <button id="undress" type="button" class="btn small">모두 벗기</button>
        </div></div>
    </section>

    <section class="card wearing" aria-label="입은 아이템"><ul id="worn"></ul></section>
</div>`;

async function showLooks() {
    const PARTS = [
        ["hair", "머리"],
        ["face", "얼굴"],
        ["cap", "모자"],
        ["faceAccessory", "얼굴장식"],
        ["eyeAccessory", "눈장식"],
        ["earring", "귀고리"],
        ["coat", "상의"],
        ["longcoat", "한벌옷"],
        ["pants", "하의"],
        ["shoes", "신발"],
        ["glove", "장갑"],
        ["cape", "망토"],
        ["shield", "방패"],
        ["weapon", "무기"],
        ["cashWeapon", "캐시무기"],
        ["mount", "탈것"],
        ["saddle", "안장"],
        ["chair", "의자"],
        ["morph", "변신"],
    ];
    const PART_NAMES = Object.fromEntries(PARTS);
    const BODY_PARTS = ["hair", "face"];
    // The client shows only one of these at a time, and none of them belongs to a gender.
    const STAGES = ["mount", "chair", "morph"];
    const GENDERLESS = [...BODY_PARTS, ...STAGES, "saddle"];
    const WEAPON_KINDS = {
        30: "한손검",
        31: "한손도끼",
        32: "한손둔기",
        33: "단검",
        37: "완드",
        38: "스태프",
        40: "두손검",
        41: "두손도끼",
        42: "두손둔기",
        43: "창",
        44: "폴암",
        45: "활",
        46: "석궁",
        47: "아대",
        48: "너클",
        49: "건",
    };
    const HAIR_COLORS = ["검정", "빨강", "주황", "노랑", "초록", "파랑", "보라", "갈색"];
    const EYE_COLORS = ["검정", "파랑", "빨강", "초록", "갈색", "에메랄드", "보라", "자수정", "흰색"];
    const POSES = [
        ["stand", "서기"],
        ["walk", "걷기"],
        ["alert", "경계"],
        ["jump", "점프"],
        ["fly", "날기"],
        ["prone", "엎드리기"],
        ["sit", "앉기"],
        ["ladder", "사다리"],
        ["rope", "밧줄"],
        ["dead", "사망"],
    ];
    const ACTION_NAMES = {
        stand1: "서기 (한손)",
        stand2: "서기 (두손)",
        walk1: "걷기 (한손)",
        walk2: "걷기 (두손)",
        alert: "경계",
        swingO1: "한손 휘두르기 1",
        swingO2: "한손 휘두르기 2",
        swingO3: "한손 휘두르기 3",
        swingOF: "한손 휘두르기 마무리",
        swingT1: "두손 휘두르기 1",
        swingT2: "두손 휘두르기 2",
        swingT3: "두손 휘두르기 3",
        swingTF: "두손 휘두르기 마무리",
        swingP1: "폴암 휘두르기 1",
        swingP2: "폴암 휘두르기 2",
        swingPF: "폴암 휘두르기 마무리",
        stabO1: "한손 찌르기 1",
        stabO2: "한손 찌르기 2",
        stabOF: "한손 찌르기 마무리",
        stabT1: "두손 찌르기 1",
        stabT2: "두손 찌르기 2",
        stabTF: "두손 찌르기 마무리",
        shoot1: "활 쏘기",
        shoot2: "석궁 쏘기",
        shootF: "쏘기 마무리",
        heal: "힐",
        proneStab: "엎드려 찌르기",
        prone: "엎드리기",
        fly: "날기",
        jump: "점프",
        ladder: "사다리",
        rope: "밧줄",
        dead: "사망",
        sit: "앉기",
        walk: "걷기",
        stand: "서기",
        tired: "지침",
    };
    const EMOTION_NAMES = {
        blink: "기본 (눈 깜빡임)",
        hit: "맞음",
        smile: "웃음",
        troubled: "곤란",
        cry: "울음",
        angry: "화남",
        bewildered: "당황",
        stunned: "놀람",
        vomit: "메스꺼움",
        oops: "이런",
        cheers: "신남",
        chu: "뽀뽀",
        wink: "윙크",
        pain: "아픔",
        glitter: "반짝임",
        blaze: "불타는 눈",
        shine: "빛남",
        love: "사랑",
        despair: "절망",
        hum: "콧노래",
        bowing: "인사",
        hot: "뜨거움",
        dam: "멍함",
    };
    const CARDS_AT_ONCE = 90;

    const root = $("#looks");
    if (root === null) return;
    const at = (id) => $(`#${id}`, root);
    const choose = (list) => list[Math.floor(Math.random() * list.length)];

    let catalog;
    let places;
    try {
        ({ catalog, places } = await Art.open());
    } catch (error) {
        at("note").hidden = false;
        at("note").textContent = error.message;
        return;
    }
    // Another page may have come while the pictures were on their way.
    if (!root.isConnected) return;

    const START = {
        skin: 0,
        gender: 0,
        hair: 30030,
        face: 20000,
        coat: 1040002,
        pants: 1060002,
        shoes: 1072001,
        weapon: 1302000,
    };
    const state = {
        look: { ...START },
        action: "stand",
        emotion: "blink",
        right: false,
        zoom: 2,
        backdrop: "plain",
        speed: { walk: 100, attack: 6 },
        playing: true,
        ...fromAddress(),
    };
    let part = "hair";
    let shown = [];
    let character = null;
    let player = null;
    let changes = 0;

    // The address keeps the look, so that it can be shared or opened from another page.
    function fromAddress() {
        const values = now.params;
        if (!values.size) return {};
        const look = { skin: Number(values.get("skin")) || 0, gender: Number(values.get("gender")) || 0 };
        for (const [name] of PARTS)
            if (places[name].has(Number(values.get(name)))) look[name] = Number(values.get(name));
        if (!catalog.parts.skin.some((entry) => entry.id === 2000 + look.skin)) look.skin = 0;
        if (Number(values.get("mastery"))) look.mastery = Number(values.get("mastery"));
        const out = { look, right: values.has("right") };
        const action = values.get("action");
        if (action in catalog.actionByName || POSES.some(([name]) => name === action)) out.action = action;
        if (catalog.emotions.includes(values.get("emotion"))) out.emotion = values.get("emotion");
        return out;
    }

    function toAddress() {
        const { look, action, emotion, right } = state;
        const worn = Object.fromEntries(Object.entries(look).filter(([, value]) => value));
        const rest = { action, emotion: emotion === "blink" ? "" : emotion, right: right ? 1 : "" };
        history.replaceState(null, "", addressOf("looks", { ...worn, ...rest }));
    }

    function icon(name, id) {
        const out = document.createElement("span");
        out.className = "icon";
        Art.iconOf(out, name, id);
        return out;
    }

    const nameOf = (name, id) => places[name].get(id)?.entry.name || "이름 없음";

    // The last digit of a hair is its colour, the hundreds digit of a face is the colour of the eyes.
    const colorOf = (name, id) => (name === "hair" ? id % 10 : Math.floor(id / 100) % 10);
    const colorStep = (name) => (name === "hair" ? 1 : 100);
    const colorless = (name, id) => id - colorOf(name, id) * colorStep(name);

    function colorsOf(name, id) {
        const first = colorless(name, id);
        return [...Array(10).keys()]
            .map((color) => first + color * colorStep(name))
            .filter((each) => places[name].has(each));
    }

    // Item numbers of equipment carry the gender in the thousands digit: 0 male, 1 female, others both.
    const fits = (id) => {
        const gender = Math.floor(id / 1000) % 10;
        return gender > 1 || gender === state.look.gender;
    };

    function listed() {
        const text = at("search").value.trim().toLowerCase();
        const kind = Number(at("kind").value);
        const held = Math.floor(state.look.weapon / 10000) % 100;
        const colored = BODY_PARTS.includes(part);
        const styles = new Set();
        return catalog.parts[part].filter((entry) => {
            if (at("named").checked && !entry.name) return false;
            if (!GENDERLESS.includes(part) && at("own-gender").checked && !fits(entry.id)) return false;
            if (part === "weapon" && kind && Math.floor(entry.id / 10000) % 100 !== kind) return false;
            if (part === "cashWeapon" && !entry.kinds?.includes(held)) return false;
            if (part === "saddle" && !entry.kinds?.includes(state.look.mount)) return false;
            if (text && !String(entry.id).includes(text) && !entry.name?.toLowerCase().includes(text)) return false;
            if (!colored) return true;
            const style = colorless(part, entry.id);
            if (styles.has(style)) return false;
            styles.add(style);
            return true;
        });
    }

    const isWorn = (id) =>
        BODY_PARTS.includes(part)
            ? !!state.look[part] && colorless(part, state.look[part]) === colorless(part, id)
            : state.look[part] === id;

    function card(entry) {
        const out = document.createElement("button");
        out.type = "button";
        out.className = "item";
        out.dataset.id = entry.id;
        out.title = `${entry.name || "이름 없음"} (${entry.id})`;
        out.setAttribute("aria-pressed", isWorn(entry.id));
        const text = document.createElement("span");
        const title = document.createElement("b");
        title.textContent = entry.name || "이름 없음";
        const detail = document.createElement("small");
        detail.textContent = [
            entry.id,
            entry.level && `Lv ${entry.level}`,
            entry.cash && !BODY_PARTS.includes(part) && "캐시",
            entry.partial && "일부만",
        ]
            .filter(Boolean)
            .join(" · ");
        text.append(title, detail);
        out.append(icon(part, entry.id), text);
        return out;
    }

    function addCards() {
        const from = at("grid").childElementCount;
        at("grid").append(...shown.slice(from, from + CARDS_AT_ONCE).map(card));
    }

    function noteOf() {
        if (part === "cashWeapon" && !state.look.weapon)
            return "캐시무기는 무기 위에 덧씌웁니다. 무기를 먼저 골라 주세요.";
        if (part === "saddle" && !state.look.mount) return "안장은 탈것 위에 얹습니다. 탈것을 먼저 골라 주세요.";
        if (!shown.length) return "맞는 아이템이 없습니다.";
        if (part === "mount" && at("named").checked)
            return "탈것은 이름 없는 것이 더 많습니다. ‘이름 있는 것만’을 끄면 모두 보입니다.";
        if (part === "chair")
            return "‘일부만’이 붙은 의자는 더 새로운 클라이언트용 그림이나 자세가 더 있습니다. 우리 클라이언트가 그리는 만큼만 보여 줍니다.";
        return "";
    }

    function drawList() {
        shown = listed();
        at("count").textContent = `${shown.length.toLocaleString()}개`;
        at("kind").hidden = part !== "weapon";
        at("own-gender").parentElement.hidden = GENDERLESS.includes(part);
        const reason = noteOf();
        at("note").textContent = reason;
        at("note").hidden = !reason;
        at("grid").replaceChildren();
        at("grid").scrollTop = 0;
        addCards();
        for (const button of at("parts").children) button.setAttribute("aria-pressed", button.dataset.part === part);
    }

    function markList() {
        for (const button of at("grid").children)
            button.setAttribute("aria-pressed", isWorn(Number(button.dataset.id)));
    }

    function put(name, id) {
        const { look } = state;
        if (id) look[name] = id;
        else delete look[name];
        if (name === "coat" && id) delete look.longcoat;
        if (name === "longcoat" && id) {
            delete look.coat;
            delete look.pants;
        }
        if (name === "pants" && id) delete look.longcoat;
        if (name === "weapon") {
            const kinds = places.cashWeapon.get(look.cashWeapon)?.entry.kinds;
            if (!kinds?.includes(Math.floor(id / 10000) % 100)) delete look.cashWeapon;
        }
        if (STAGES.includes(name) && id) {
            for (const other of STAGES) if (other !== name) delete look[other];
            if (name === "chair") state.action = "sit";
        }
        if (!places.saddle.get(look.saddle)?.entry.kinds?.includes(look.mount)) delete look.saddle;
    }

    function drawWorn() {
        at("worn").replaceChildren(
            ...PARTS.map(([name, label]) => {
                const id = state.look[name];
                const row = document.createElement("li");
                const title = document.createElement("em");
                title.textContent = label;
                row.append(title);
                const text = document.createElement("span");
                if (!id) {
                    text.textContent = "비어 있음";
                    text.className = "faint";
                    row.append(text);
                    return row;
                }
                const number = document.createElement("small");
                number.textContent = `번호 ${id}`;
                text.append(nameOf(name, id), document.createElement("br"), number);
                const remove = document.createElement("button");
                remove.type = "button";
                remove.className = "btn small";
                remove.textContent = "✕";
                remove.setAttribute("aria-label", `${label} 벗기`);
                remove.onclick = () => {
                    put(name, 0);
                    refresh();
                };
                row.append(icon(name, id), text, remove);
                return row;
            }),
        );
    }

    function drawColors(holder, name, labels) {
        const id = state.look[name];
        holder.replaceChildren(
            ...(id ? colorsOf(name, id) : []).map((each) => {
                const button = document.createElement("button");
                button.type = "button";
                button.className = "btn small";
                button.textContent = labels[colorOf(name, each)] ?? colorOf(name, each);
                button.setAttribute("aria-pressed", each === id);
                button.onclick = () => {
                    put(name, each);
                    refresh();
                };
                return button;
            }),
        );
    }

    function toggles(holder, choices, chosen, pick) {
        holder.replaceChildren(
            ...choices.map(([value, label]) => {
                const button = document.createElement("button");
                button.type = "button";
                button.className = "btn small";
                button.textContent = label;
                button.setAttribute("aria-pressed", value === chosen);
                button.onclick = () => pick(value);
                return button;
            }),
        );
    }

    const actionName = () => character.action(state.action);

    function drawActions() {
        const groups = { "변신 동작": [], "기본 동작": [], "공격 동작": [], "스킬 동작": [], "유령 동작": [] };
        for (const name of character.actions()) {
            const group = state.look.morph
                ? "변신 동작"
                : name.startsWith("ghost")
                  ? "유령 동작"
                  : catalog.actionByName[name].borrowed
                    ? "스킬 동작"
                    : Avatar.pace(name) === "attack"
                      ? "공격 동작"
                      : "기본 동작";
            groups[group].push(new Option(ACTION_NAMES[name] ? `${ACTION_NAMES[name]} · ${name}` : name, name));
        }
        at("action").replaceChildren(
            ...Object.entries(groups)
                .filter(([, options]) => options.length)
                .map(([label, options]) => {
                    const group = document.createElement("optgroup");
                    group.label = label;
                    group.append(...options);
                    return group;
                }),
        );
    }

    function drawControls() {
        const name = actionName();
        toggles(at("poses"), POSES, state.action, setAction);
        for (const [index, [pose]] of POSES.entries())
            at("poses").children[index].disabled = !character.can(character.action(pose));
        toggles(
            at("genders"),
            [
                [0, "남"],
                [1, "여"],
            ],
            state.look.gender,
            (gender) => {
                state.look.gender = gender;
                drawList();
                refresh();
            },
        );
        toggles(
            at("skins"),
            catalog.parts.skin.map(({ id }) => [id - 2000, String(id - 2000)]),
            state.look.skin,
            (skin) => {
                state.look.skin = skin;
                refresh();
            },
        );
        drawColors(at("hair-colors"), "hair", HAIR_COLORS);
        drawColors(at("eye-colors"), "face", EYE_COLORS);
        at("action").value = name;
        at("emotion").value = state.emotion;
        at("zoom").value = state.zoom;
        at("backdrop").value = state.backdrop;
        at("scene").dataset.backdrop = state.backdrop;
        at("play").textContent = state.playing ? "멈춤" : "재생";

        const levels = character.masteryLevels();
        at("mastery").disabled = levels < 2;
        Object.assign(at("mastery"), { min: 0, max: Math.max(levels - 1, 0), value: state.look.mastery ?? 0 });
        at("mastery-value").textContent = levels < 2 ? "없음" : `${at("mastery").value}단계`;

        const pace = character.pace(name);
        at("speed-name").textContent = { walk: "이동속도", attack: "공격속도" }[pace] ?? "속도";
        at("speed").disabled = !pace;
        if (pace === "walk") Object.assign(at("speed"), { min: 70, max: 140, value: state.speed.walk });
        if (pace === "attack") Object.assign(at("speed"), { min: 2, max: 10, value: state.speed.attack });
        at("speed-value").textContent =
            pace === "walk" ? `${state.speed.walk}%` : pace === "attack" ? `${state.speed.attack}단계` : "고정";
    }

    function setAction(name) {
        state.action = name;
        startPlayer();
        drawControls();
        toAddress();
    }

    function startPlayer() {
        player = character.play(actionName(), { emotion: state.emotion, speed: state.speed });
    }

    /** Loads what the look needs and shows it, unless another change came in between. */
    async function refresh() {
        const change = ++changes;
        toAddress();
        markList();
        drawWorn();
        try {
            const loaded = await Avatar.character({ ...state.look });
            if (change !== changes || !root.isConnected) return;
            const weaponChanged = character?.look.weapon !== state.look.weapon;
            character = loaded;
            if (weaponChanged) state.speed.attack = character.attackSpeed();
            if (!character.can(actionName())) state.action = "stand";
            startPlayer();
            drawActions();
            drawControls();
            at("problem").hidden = true;
        } catch (error) {
            at("problem").hidden = false;
            at("problem").textContent = error.message;
        }
    }

    function drawStage() {
        const canvas = at("canvas");
        const { clientWidth, clientHeight } = canvas;
        if (canvas.width !== clientWidth || canvas.height !== clientHeight) {
            canvas.width = clientWidth;
            canvas.height = clientHeight;
        }
        const context = canvas.getContext("2d");
        context.clearRect(0, 0, canvas.width, canvas.height);
        context.imageSmoothingEnabled = false;
        context.save();
        // The feet stand low in the stage, lower when zoomed in, so that hats and weapons have room.
        context.translate(Math.round(canvas.width / 2), Math.round(canvas.height * 0.78));
        context.scale(state.zoom, state.zoom);
        player.paint(context, { facingRight: state.right });
        context.restore();
        at("frame").textContent = `${player.index + 1} / ${player.steps.length} · ${Math.round(player.delay)}ms`;
    }

    let before = performance.now();
    function tick(time) {
        if (!root.isConnected) return;
        if (player) {
            if (state.playing) player.advance(time - before);
            drawStage();
        }
        before = time;
        requestAnimationFrame(tick);
    }

    function save(canvas, name) {
        canvas.toBlob((blob) => {
            const link = document.createElement("a");
            link.href = URL.createObjectURL(blob);
            link.download = name;
            link.click();
            setTimeout(() => URL.revokeObjectURL(link.href), 1000);
        });
    }

    function strip(indexes) {
        const facing = { facingRight: state.right };
        const still = character.play(actionName(), { emotion: state.emotion, speed: state.speed });
        still.emotionFrame = player.emotionFrame;
        still.chairTime = player.chairTime;
        const all = indexes.map((index) => {
            still.show(index);
            return still.bounds(facing);
        });
        const [left, top] = [0, 1].map((side) => Math.min(...all.map((bounds) => bounds[side])));
        const [right, bottom] = [2, 3].map((side) => Math.max(...all.map((bounds) => bounds[side])));
        const canvas = document.createElement("canvas");
        canvas.width = (right - left) * indexes.length;
        canvas.height = bottom - top;
        const context = canvas.getContext("2d");
        indexes.forEach((index, column) => {
            context.setTransform(1, 0, 0, 1, column * (right - left) - left, -top);
            still.show(index);
            still.paint(context, facing);
        });
        return canvas;
    }

    function randomize() {
        const { look } = state;
        const gender = Math.round(Math.random());
        const pick = (name, chance, when = () => true) => {
            const list = catalog.parts[name].filter((entry) => entry.name && when(entry));
            look[name] = Math.random() < chance && list.length ? choose(list).id : 0;
        };
        look.gender = gender;
        look.skin = choose(catalog.parts.skin.slice(0, 5)).id - 2000;
        const wearable = (entry) => fits(entry.id);
        pick("hair", 1);
        pick("face", 1);
        pick("cap", 0.5, wearable);
        pick("faceAccessory", 0.2, wearable);
        pick("eyeAccessory", 0.2, wearable);
        pick("earring", 0.4, wearable);
        pick("longcoat", 0.4, wearable);
        pick("coat", look.longcoat ? 0 : 1, wearable);
        pick("pants", look.longcoat ? 0 : 1, wearable);
        pick("shoes", 0.9, wearable);
        pick("glove", 0.6, wearable);
        pick("cape", 0.5, wearable);
        pick("weapon", 0.9, wearable);
        const kind = Math.floor(look.weapon / 10000) % 100;
        pick("shield", look.weapon && kind < 40 ? 0.4 : 0, wearable);
        pick("cashWeapon", look.weapon ? 0.3 : 0, (entry) => entry.kinds?.includes(kind));
        for (const [name] of PARTS) if (!look[name]) delete look[name];
        delete look.morph;
    }

    at("parts").append(
        ...PARTS.map(([name, label]) => {
            const button = document.createElement("button");
            button.type = "button";
            button.className = "btn small";
            button.dataset.part = name;
            button.textContent = label;
            button.onclick = () => {
                part = name;
                drawList();
            };
            return button;
        }),
    );
    at("kind").append(
        new Option("모든 무기", 0),
        ...Object.entries(WEAPON_KINDS).map(([kind, label]) => new Option(label, kind)),
    );

    at("emotion").append(
        ...catalog.emotions.map((name) => new Option(`${EMOTION_NAMES[name] ?? name} · ${name}`, name)),
    );

    at("grid").onclick = (event) => {
        const button = event.target.closest(".item");
        if (!button) return;
        const id = Number(button.dataset.id);
        if (isWorn(id) && !BODY_PARTS.includes(part)) put(part, 0);
        else {
            // A new hair or face keeps the colour chosen before, when it comes in that colour.
            const kept = BODY_PARTS.includes(part) && state.look[part] && colorOf(part, state.look[part]);
            put(part, (kept && colorsOf(part, id).find((each) => colorOf(part, each) === kept)) || id);
        }
        refresh();
    };
    at("grid").onscroll = () => {
        const grid = at("grid");
        if (grid.scrollTop + grid.clientHeight > grid.scrollHeight - 400) addCards();
    };
    for (const id of ["search", "kind", "own-gender", "named"]) at(id).oninput = drawList;

    at("play").onclick = () => {
        state.playing = !state.playing;
        drawControls();
    };
    const stepBy = (count) => {
        state.playing = false;
        player.show(player.index + count);
        drawControls();
    };
    at("previous").onclick = () => stepBy(-1);
    at("next").onclick = () => stepBy(1);
    at("action").onchange = () => setAction(at("action").value);
    at("emotion").onchange = () => {
        state.emotion = at("emotion").value;
        startPlayer();
        toAddress();
    };
    at("speed").oninput = () => {
        state.speed[character.pace(actionName())] = Number(at("speed").value);
        drawControls();
    };
    at("mastery").oninput = () => {
        state.look.mastery = Number(at("mastery").value);
        character.look.mastery = state.look.mastery;
        drawControls();
        toAddress();
    };
    at("turn").onclick = () => {
        state.right = !state.right;
        toAddress();
    };
    at("zoom").onchange = () => {
        state.zoom = Number(at("zoom").value);
    };
    at("backdrop").onchange = () => {
        state.backdrop = at("backdrop").value;
        drawControls();
    };
    at("save").onclick = () => save(strip([player.index]), `${actionName()}-${player.index}.png`);
    at("save-all").onclick = () => save(strip(player.steps.map((_, index) => index)), `${actionName()}.png`);
    at("copy").onclick = async () => {
        await navigator.clipboard.writeText(location.href);
        at("copy").textContent = "복사했습니다";
        setTimeout(() => (at("copy").textContent = "주소 복사"), 1500);
    };
    at("random").onclick = () => {
        randomize();
        drawList();
        refresh();
    };
    at("undress").onclick = () => {
        const { skin, gender, hair, face } = state.look;
        state.look = { skin, gender, hair, face };
        refresh();
    };
    drawList();
    await refresh();
    requestAnimationFrame(tick);
}
