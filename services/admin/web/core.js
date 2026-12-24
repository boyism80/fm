const $ = (selector, root = document) => root.querySelector(selector);
const $$ = (selector, root = document) => [...root.querySelectorAll(selector)];
const comma = (value) => Number(value).toLocaleString("ko-KR");
const sum = (list, value) => list.reduce((total, one) => total + value(one), 0);
const MARKS = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" };
const esc = (text) => String(text ?? "").replace(/[&<>"']/g, (mark) => MARKS[mark]);
const UNSUPPORTED = "현재 지원하지 않는 기능입니다.";
const unsupported = `<p class="pad faint">${UNSUPPORTED}</p>`;

const CLASSES = {
    0: "초보자",
    100: "검사",
    110: "파이터",
    111: "크루세이더",
    112: "히어로",
    120: "페이지",
    121: "나이트",
    122: "팔라딘",
    130: "스피어맨",
    131: "용기사",
    132: "다크나이트",
    200: "매지션",
    210: "위자드(불,독)",
    211: "메이지(불,독)",
    212: "아크메이지(불,독)",
    220: "위자드(얼음,번개)",
    221: "메이지(얼음,번개)",
    222: "아크메이지(얼음,번개)",
    230: "클레릭",
    231: "프리스트",
    232: "비숍",
    300: "아처",
    310: "헌터",
    311: "레인저",
    312: "보우마스터",
    320: "사수",
    321: "저격수",
    322: "신궁",
    400: "로그",
    410: "어쌔신",
    411: "허밋",
    412: "나이트로드",
    420: "시프",
    421: "시프마스터",
    422: "섀도어",
    500: "해적",
    510: "인파이터",
    511: "버커니어",
    512: "바이퍼",
    520: "건슬링거",
    521: "발키리",
    522: "캡틴",
    800: "매니저",
    900: "GM",
    910: "슈퍼 GM",
    1000: "노블레스",
};
const KNIGHTS = { 11: "소울마스터", 12: "플레임위자드", 13: "윈드브레이커", 14: "나이트워커", 15: "스트라이커" };
const classOf = (id) => CLASSES[id] ?? KNIGHTS[Math.floor(id / 100)] ?? `클래스 ${id}`;

/** An answer of the server that is not what was asked for. */
class Refused extends Error {
    constructor(message, status) {
        super(message);
        this.status = status;
    }
}
async function ask(path, options) {
    const response = await fetch(`/api/${path}`, options).catch(() => {
        throw new Refused("운영툴 서버에 연결할 수 없습니다.", 0);
    });
    const reply = await response.json().catch(() => ({}));
    if (!response.ok) {
        throw new Refused(reply.error ?? "서버에서 문제가 생겼습니다.", response.status);
    }
    return reply;
}
const get = (path, params = {}) => {
    const query = new URLSearchParams(Object.entries(params).filter(([, value]) => value != null && value !== ""));
    return ask(`${path}?${query}`);
};
const post = (path, body = {}) =>
    ask(path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });

/** The worlds with their channels as of the last look, and who is signed in. */
let worlds = [];
let me = null;
async function refreshWorlds() {
    worlds = await get("state");
    for (const one of worlds) {
        one.online = sum(one.channels, (channel) => channel.online);
    }
}

const MENU = [
    ["", [["home", "홈"]]],
    [
        "유저",
        [
            ["users", "유저"],
            ["guilds", "길드"],
            ["ranking", "랭킹"],
        ],
    ],
    [
        "지급과 경제",
        [
            ["give", "지급"],
            ["coupons", "쿠폰"],
            ["shops", "상점 검색"],
        ],
    ],
    [
        "게임 운영",
        [
            ["notice", "공지"],
            ["npcs", "플레이어 NPC"],
            ["looks", "외형 미리보기"],
        ],
    ],
    [
        "서버",
        [
            ["servers", "채널"],
            ["failures", "저장 실패"],
        ],
    ],
    [
        "관리",
        [
            ["records", "운영 기록"],
            ["operators", "운영자"],
        ],
    ],
];

/** The address says it all: #/<world or all>/<page>/<rest>?<filters>. A link to it opens the same view. */
const now = { scope: null, page: "home", rest: [], params: new URLSearchParams() };
function readAddress() {
    const [path, query = ""] = location.hash.slice(2).split("?");
    const [scope = "all", page = "home", ...rest] = path.split("/");
    // A single world leaves nothing to choose.
    const chosen = worlds.length === 1 ? worlds[0] : worlds.find((one) => String(one.id) === scope);
    now.scope = chosen?.id ?? null;
    now.page = page || "home";
    now.rest = rest;
    now.params = new URLSearchParams(query);
}
function link(page, params = {}, scope = now.scope) {
    const query = new URLSearchParams(Object.entries(params).filter(([, value]) => value !== "" && value != null));
    return `#/${scope ?? "all"}/${page}${query.size > 0 ? `?${esc(query)}` : ""}`;
}
const addressOf = (page, params, scope) => link(page, params, scope).replaceAll("&amp;", "&");
const here = (changed) => [[now.page, ...now.rest].join("/"), { ...Object.fromEntries(now.params), ...changed }];
const param = (name) => now.params.get(name) ?? "";
/** What is asked of the server about the page in view: its world and its filters. */
const asked = (more = {}) => ({ world: now.scope, ...Object.fromEntries(now.params), ...more });
const worldOf = (id) => worlds.find((one) => one.id === id);
const world = () => worldOf(now.scope);
const worldName = (id) => esc(id === null ? "모든 월드" : (worldOf(id)?.name ?? `월드 ${id}`));

// A channel is busy from nine tenths of its own limit on.
const isBusy = (channel) => channel.alive && channel.max > 0 && channel.online >= channel.max * 0.9;
const loadOf = (channel) => (channel.max > 0 ? Math.min(100, Math.round((channel.online / channel.max) * 100)) : 0);
const channelsOf = (scope) =>
    worlds
        .filter((one) => scope === null || one.id === scope)
        .flatMap((one) => one.channels.map((channel) => ({ world: one, channel })));
const downOf = (one) => one.channels.filter((channel) => !channel.alive).length;
const busyOf = (one) => one.channels.filter(isBusy).length;

const two = (value) => String(value).padStart(2, "0");
const dayOf = (at) => `${at.getFullYear()}-${two(at.getMonth() + 1)}-${two(at.getDate())}`;
const clockOf = (at) => `${two(at.getHours())}:${two(at.getMinutes())}`;
function when(text) {
    if (!text) {
        return "없음";
    }
    const at = new Date(text);
    const yesterday = new Date();
    yesterday.setDate(yesterday.getDate() - 1);
    if (dayOf(at) === dayOf(new Date())) {
        return `오늘 ${clockOf(at)}`;
    }
    return dayOf(at) === dayOf(yesterday) ? `어제 ${clockOf(at)}` : `${dayOf(at)} ${clockOf(at)}`;
}

/** The looks of who is on the page, for the canvases that name them. */
const looks = new Map();
function face(one) {
    if (!one || !me.hasArt) {
        return `<span class="face"></span>`;
    }
    looks.set(String(one.id), one.look);
    return `<canvas class="face" data-face="${one.id}" width="40" height="40" aria-hidden="true"></canvas>`;
}
function stage(key, name, look) {
    looks.set(String(key), look);
    const note = me.hasArt ? "" : `<p class="faint">그림 자료가 없습니다.</p>`;
    return `<div class="canvas"><canvas data-stage="${key}" role="img" aria-label="${esc(name)}의 모습"></canvas>${note}</div>`;
}
function drawAll(root) {
    // An item without pictures leaves its character undrawn, which is no reason to stop the page.
    const missing = (error) => console.warn(error);
    for (const canvas of $$("[data-face]", root)) {
        Art.face(canvas, looks.get(canvas.dataset.face)).catch(missing);
    }
    for (const canvas of $$("[data-stage]", root)) {
        Art.stage(canvas, looks.get(canvas.dataset.stage), "stand").catch(missing);
    }
    for (const node of $$("[data-icon]", root)) {
        Art.icon(node, Number(node.dataset.icon)).catch(missing);
    }
}

function placeOf(one) {
    if (one.place === null) {
        return "접속 안 함";
    }
    return one.place === "cashshop" ? "캐시샵" : `${one.place + 1}채널 · ${esc(one.map)}`;
}
function stateOf(one) {
    if (one.banned) {
        return `<span class="state off">정지</span>`;
    }
    if (one.mutedUntil) {
        return `<span class="state off">채팅 금지</span>`;
    }
    return one.place === null ? `<span class="state faint">미접속</span>` : `<span class="state on">접속 중</span>`;
}
const who = (one) =>
    `<div class="who">${face(one)}<div><a href="${link(`user/${one.id}`)}">${esc(one.name)}</a><small>${classOf(one.classId)}</small></div></div>`;
const personRow = (one, end = "") =>
    `<a href="${link(`user/${one.id}`)}">${face(one)}<div><b>${esc(one.name)}</b><small class="line">Lv.${one.level} ${classOf(one.classId)}</small></div><span class="end">${end}</span></a>`;

const card = (title, end, content) =>
    `<section class="card"><header><h2>${title}</h2>${end || ""}</header>${content}</section>`;
// Four or more columns do not fit a phone, which then needs their names in the cells.
const named = (heads, row) => {
    let index = 0;
    return row.replace(/<td/g, () => `<td data-head="${heads[index++].replace(">", "")}"`);
};
function table(heads, rows, empty = "없습니다.") {
    if (rows.length === 0) {
        return `<p class="pad faint">${empty}</p>`;
    }
    const titles = heads.map((head) =>
        head.startsWith(">") ? `<th class="num">${head.slice(1)}</th>` : `<th>${head}</th>`,
    );
    return `<div class="scroll"><table class="${heads.length > 3 ? "many" : ""}"><thead><tr>${titles.join("")}</tr></thead><tbody>${rows.map((row) => named(heads, row)).join("")}</tbody></table></div>`;
}
const facts = (pairs) =>
    `<dl class="pad">${pairs.map(([name, value]) => `<div><dt>${name}</dt><dd>${value}</dd></div>`).join("")}</dl>`;
const head = (title, note, end = "") =>
    `<div class="head"><div><h1>${title}</h1>${note ? `<p>${note}</p>` : ""}</div>${end}</div>`;
const pick = (name, options, chosen) =>
    `<div class="pick" role="group" aria-label="${name}">${options.map(([key, label]) => `<button type="button" data-pick="${key}" aria-pressed="${key === chosen}">${label}</button>`).join("")}</div>`;
const picked = (root) => $(".pick [aria-pressed=true]", root).dataset.pick;

// Filters live in the address, so a filtered list can be passed on as a link.
const filterButtons = (name, key, options) =>
    `<div class="pick" role="group" aria-label="${name}">${options.map(([value, label]) => `<button type="button" data-filter="${key}" data-value="${value}" aria-pressed="${param(key) === value}">${label}</button>`).join("")}</div>`;
const filterSelect = (name, key, options) =>
    `<select data-filter="${key}" aria-label="${name}">${options.map(([value, label]) => `<option value="${value}" ${param(key) === String(value) ? "selected" : ""}>${label}</option>`).join("")}</select>`;
const filterText = (name, key) =>
    `<input type="search" data-filter="${key}" value="${esc(param(key))}" placeholder="${name}" aria-label="${name}" />`;
const channelFilter = () =>
    now.scope === null
        ? ""
        : filterSelect("채널", "channel", [
              ["", "모든 채널"],
              ...world().channels.map((one) => [one.id, `${one.id + 1}채널`]),
          ]);

function pagerOf({ total, page, size, rows }) {
    if (total <= size) {
        return "";
    }
    const last = Math.ceil(total / size);
    const from = (page - 1) * size;
    const move = (label, to, able) =>
        able
            ? `<a class="btn small" href="${link(...here({ page: to }))}">${label}</a>`
            : `<button type="button" class="btn small" disabled>${label}</button>`;
    return `<div class="pager"><small>전체 ${comma(total)}개 중 ${comma(from + 1)}~${comma(from + rows.length)}</small><div class="row">${move("이전", page - 1, page > 1)}<small>${comma(page)} / ${comma(last)}</small>${move("다음", page + 1, page < last)}</div></div>`;
}

/** A field that finds an item by name and keeps the number of the chosen one. */
const picker = (source, name, label, value = "") =>
    `<div class="field picker" data-picker="${source}"><span>${label}</span><input type="search" autocomplete="off" value="${esc(value)}" aria-label="${label}" placeholder="이름이나 번호로 찾아 고르기" /><input type="hidden" name="${name}" /><div class="panel" hidden></div></div>`;

const cellOf = ({ world: one, channel }) => {
    const says = `${esc(one.name)} ${channel.id + 1}채널, ${channel.alive ? `${channel.online} / ${channel.max}명` : "멈춤"}`;
    return `<a class="cell ${channel.alive ? "" : "down"}" style="--load:${loadOf(channel)}" tabindex="-1" title="${says}" aria-label="${says}" href="${link("servers", { channel: channel.id }, one.id)}"></a>`;
};
const oddOf = (one) =>
    [downOf(one) && `<span class="bad">멈춤 ${downOf(one)}</span>`, busyOf(one) && `혼잡 ${busyOf(one)}`]
        .filter(Boolean)
        .join(" · ");
const legend = `<div class="legend"><span><i class="cell" style="--load:5"></i>한산</span><span><i class="cell" style="--load:50"></i>절반</span><span><i class="cell" style="--load:100"></i>가득 참</span><span><i class="cell down"></i>멈춤</span></div>`;
const barOf = (channel) => `<div class="bar"><i style="width:${loadOf(channel)}%"></i></div>`;

/** The pages of one world ask which one while all of them are chosen. */
const chooseWorld = (title, note) =>
    head(title, note) +
    card(
        "월드 고르기",
        `<small>월드마다 따로 있는 자료입니다.</small>`,
        `<div class="choose">${worlds.map((one) => `<a href="${link(now.page, {}, one.id)}"><b>${esc(one.name)}</b><small>${comma(one.online)}명 접속</small></a>`).join("")}</div>`,
    );
