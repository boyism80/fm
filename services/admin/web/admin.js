function say(text) {
    const toast = $("#toast");
    toast.textContent = text;
    toast.classList.add("show");
    clearTimeout(toast.timer);
    toast.timer = setTimeout(() => toast.classList.remove("show"), 2600);
}

function openDialog(content, submit) {
    const dialog = $("#ask");
    const form = $("form", dialog);
    form.innerHTML = content;
    form.onsubmit = submit;
    if (!dialog.open) {
        dialog.showModal();
    }
}
const tell = (title, content) =>
    openDialog(`<h2>${title}</h2>${content}<div class="row"><button class="btn main">닫기</button></div>`, null);

/** Asks before something is changed. The dialog stays with the reason while the change is refused. */
function confirmWith({ title, content = "", label, bad, run, done, after }) {
    openDialog(
        `<h2>${esc(title)}</h2>${content}<p class="bad" role="alert" hidden></p><div class="row"><button type="button" class="btn" data-close>취소</button><button class="btn main ${bad ? "danger" : ""}">${label}</button></div>`,
        async (event) => {
            event.preventDefault();
            const form = event.target;
            const button = $("button.main", form);
            button.disabled = true;
            button.classList.add("busy");
            try {
                const reply = await run(form);
                $("#ask").close();
                if (after) {
                    after(reply);
                } else {
                    say(done);
                    show();
                }
            } catch (error) {
                $("[role=alert]", form).textContent = error.message;
                $("[role=alert]", form).hidden = false;
            } finally {
                button.disabled = false;
                button.classList.remove("busy");
            }
        },
    );
}

/** The worlds that the form on the page would reach. */
function reached() {
    const boxes = $$("[name=world]");
    return boxes.length ? boxes.filter((box) => box.checked).map((box) => worldOf(Number(box.value))) : worlds;
}
function reachText() {
    const list = reached();
    const channels = list.flatMap((one) => one.channels).filter((channel) => channel.alive);
    return `${list.length === 1 ? list[0].name : `${list.length}개 월드`}, 가동 중인 ${channels.length}채널, ${comma(sum(channels, (channel) => channel.online))}명`;
}
function showReach() {
    const list = reached();
    if ($("#worlds-chosen")) {
        $("#worlds-chosen").textContent = `${list.length} / ${worlds.length}`;
    }
    if ($("#notice-total")) {
        $("#notice-total").textContent = list.length ? `받는 곳: ${reachText()}` : "월드를 골라 주세요.";
    }
}
function showNotice() {
    const form = $("[data-send=notice]");
    if (form !== null) {
        const kind = picked(form);
        $("#notice-shown").className = kind === "scroll" ? "scroll-text" : kind;
        $("#notice-shown").textContent = form.message.value || "공지 내용이 여기에 보입니다.";
    }
}
function showCoupon() {
    const form = $("[data-send=coupons]");
    if (form !== null) {
        const label = { nx: "캐시", point: "메이플포인트", meso: "메소" }[picked(form)];
        $("#coupon-value").innerHTML = label
            ? `<label class="field"><span>${label}</span><input type="number" name="value" min="1" max="2147483647" required /></label>`
            : picker("commodities", "value", "캐시샵 상품");
    }
}

/** Tells which worlds failed, or what came of all of them. */
function afterWorlds(outcomes, done) {
    const failed = outcomes.filter((one) => one.error !== null);
    if (failed.length > 0) {
        tell(
            `${outcomes.length}개 월드 중 ${failed.length}개에서 실패했습니다`,
            `<div class="list">${failed.map((one) => `<div><div><b>${worldName(one.worldId)}</b><small class="line">${esc(one.error)}</small></div></div>`).join("")}</div>`,
        );
        return;
    }
    done();
}
const SENDS = {
    give: askGive,
    notice: (form) => ({
        title: `${reachText()}에게 공지를 보낼까요?`,
        content: `<p>${esc(form.message.value)}</p>`,
        label: "공지 보내기",
        run: () =>
            post("notice", {
                worldIds: reached().map((one) => one.id),
                kind: picked(form),
                message: form.message.value,
            }),
        after: (outcomes) =>
            afterWorlds(outcomes, () => {
                say("공지를 보냈습니다.");
                form.message.value = "";
                showNotice();
            }),
    }),
    coupons(form) {
        if (form.value.value === "") {
            throw new Refused("목록에서 상품을 골라 주세요.");
        }
        const count = Number(form.count.value);
        const list = reached();
        return {
            title:
                list.length === 1
                    ? `${list[0].name}에 쿠폰 ${count}장을 만들까요?`
                    : `${list.length}개 월드에 쿠폰을 ${count}장씩 만들까요?`,
            label: "쿠폰 만들기",
            run: () =>
                post("coupons", {
                    worldIds: list.map((one) => one.id),
                    kind: picked(form),
                    value: Number(form.value.value),
                    count,
                }),
            after(outcomes) {
                show();
                afterWorlds(outcomes, () =>
                    tell(
                        "쿠폰을 만들었습니다",
                        outcomes
                            .map(
                                (one) =>
                                    `<label class="field"><span>${worldName(one.worldId)} · ${one.codes.length}장</span><textarea rows="${Math.min(8, one.codes.length)}" readonly>${esc(one.codes.join("\n"))}</textarea></label>`,
                            )
                            .join(""),
                    ),
                );
            },
        };
    },
    time: (form) => ({
        title: `${world().name}의 서버 시간을 바꿀까요?`,
        content: `<p><b>${form.datetime.value.replace("T", " ")}</b></p><p class="faint">이 월드의 모든 채널에 적용됩니다. 시간으로 열리는 콘텐츠에 영향을 줍니다.</p>`,
        label: "시간 바꾸기",
        run: () => post("time", { worldId: now.scope, datetime: `${form.datetime.value.replace("T", " ")}:00` }),
        done: "서버 시간을 바꿨습니다.",
    }),
};

function showWorlds() {
    const text = $("#worlds-text").value.trim();
    // A filter such as the page or a channel means nothing in another world, so only the page is kept.
    const page = now.page === "user" ? "users" : now.page;
    const row = (one) =>
        `<a href="${link(page, {}, one.id)}" ${one.id === now.scope ? `aria-current="true"` : ""}><span>${esc(one.name)}${downOf(one) ? ` <span class="bad" title="멈춘 채널이 있음">멈춤 ${downOf(one)}</span>` : ""}</span><small>${comma(one.online)}명</small></a>`;
    const every = `<a href="${link(page, {}, null)}" ${now.scope === null ? `aria-current="true"` : ""}><span>모든 월드</span><small>${comma(sum(worlds, (one) => one.online))}명</small></a>`;
    $("#worlds-list").innerHTML =
        (text ? "" : every) +
        (worlds
            .filter((one) => one.name.includes(text))
            .map(row)
            .join("") || `<p class="faint">그런 월드가 없습니다.</p>`);
}
function openWorlds(open) {
    $("#worlds").hidden = !open;
    $("#scope").setAttribute("aria-expanded", open);
    if (open) {
        $("#worlds-text").value = "";
        showWorlds();
        $("#worlds-text").focus();
    }
}

/** Waits for a pause in the typing. An answer that comes after newer typing is dropped. */
function typed(node, find, show) {
    clearTimeout(node.waiting);
    node.asked = (node.asked ?? 0) + 1;
    const { asked } = node;
    node.waiting = setTimeout(async () => {
        const found = await find().catch(() => null);
        if (asked === node.asked && found !== null) {
            show(found);
        }
    }, 180);
}

function showFound() {
    const text = $("#find-text").value.trim();
    const has = (value) => value.toLowerCase().includes(text.toLowerCase());
    const row = ([href, name, note]) => `<a href="${href}"><b>${esc(name)}</b><small>${note}</small></a>`;
    const near = text
        ? [
              ...MENU.flatMap(([, pages]) => pages)
                  .filter(([, label]) => has(label))
                  .slice(0, 3)
                  .map(([page, label]) => [link(page), label, "메뉴"]),
              ...worlds
                  .filter((one) => has(one.name))
                  .slice(0, 3)
                  .map((one) => [link("home", {}, one.id), one.name, "월드"]),
          ]
        : [];
    $("#found").hidden = near.length === 0;
    $("#found").innerHTML = near.map(row).join("");
    typed(
        $("#found"),
        async () => (text ? Promise.all([get("users", { q: text }), get("guilds", { q: text })]) : null),
        ([users, guilds]) => {
            const rows = [
                ...near,
                ...users.rows
                    .slice(0, 6)
                    .map((one) => [
                        link(`user/${one.id}`),
                        one.name,
                        `${worldName(one.worldId)} · Lv.${one.level} ${classOf(one.classId)}`,
                    ]),
                ...guilds.rows
                    .slice(0, 3)
                    .map((one) => [link(`guilds/${one.id}`), one.name, `${worldName(one.worldId)} · 길드`]),
            ];
            $("#found").hidden = false;
            $("#found").innerHTML = rows.map(row).join("") || `<p class="faint">찾은 것이 없습니다.</p>`;
        },
    );
}

function showPicks(field) {
    const panel = $(".panel", field);
    const text = $("input[type=search]", field).value.trim();
    $("input[type=hidden]", field).value = "";
    if (!text) {
        panel.hidden = true;
    }
    typed(
        field,
        async () => (text ? get(field.dataset.picker, { q: text }) : null),
        (found) => {
            const rows = found.map((one) => {
                const notes = one.sn
                    ? [
                          one.count > 1 && `${one.count}개`,
                          one.periodDays > 0 && `${one.periodDays}일`,
                          one.gender < 2 && (one.gender === 0 ? "남" : "여"),
                          `상품 ${one.sn}`,
                      ]
                    : [one.itemId];
                return `<button type="button" data-choose="${one.sn ?? one.itemId}" data-label="${esc(one.name)}"><b>${esc(one.name)}</b><small>${notes.filter(Boolean).join(" · ")}</small></button>`;
            });
            panel.innerHTML = rows.join("") || `<p class="faint">찾은 것이 없습니다.</p>`;
            panel.hidden = false;
        },
    );
}
function choose(button) {
    const field = button.closest("[data-picker]");
    $("input[type=search]", field).value = button.dataset.label;
    const hidden = $("input[type=hidden]", field);
    hidden.value = button.dataset.choose;
    $(".panel", field).hidden = true;
    if (now.page === "shops") {
        filter("item", hidden.value);
        return;
    }
    if (giveForm()?.contains(field)) {
        findTargets();
    }
}

let shown = "";
let showing = 0;
/** Asks for the page of the address and draws it. The one before it stays until then, under a thin loading line. */
async function show({ quiet = false } = {}) {
    const turn = ++showing;
    const waiting = quiet ? 0 : setTimeout(() => $("#loading").classList.add("show"), 150);
    let content;
    try {
        if (me !== null) {
            await refreshWorlds();
        }
        readAddress();
        // Nothing but the login is drawn for anyone who is not signed in. The address is kept for after it.
        content = await (me === null ? PAGES.login : (PAGES[now.page] ?? PAGES.home))();
    } catch (error) {
        if (error.status === 401) {
            me = null;
            content = await PAGES.login();
        } else if (error instanceof Refused) {
            content = `<section class="card"><div class="pad form"><p>${esc(error.message)}</p><div class="row"><button type="button" class="btn" data-again>다시 불러오기</button></div></div></section>`;
        } else {
            throw error;
        }
    } finally {
        clearTimeout(waiting);
        if (turn === showing) {
            $("#loading").classList.remove("show");
        }
    }
    if (turn !== showing) {
        return;
    }

    // A changed filter keeps the place on the page, another page comes in at its top.
    const path = me === null ? "login" : [now.scope, now.page, ...now.rest].join("/");
    const isNew = path !== shown;
    const isTab =
        now.page === "user" && shown.split("/").slice(0, 3).join("/") === path.split("/").slice(0, 3).join("/");
    shown = path;
    $("#page").innerHTML = `<div class="view ${isNew && !isTab ? "enter" : ""}">${content}</div>`;
    if (isNew && !isTab) {
        scrollTo(0, 0);
    }
    showFrame();
    drawAll($("#page"));
    showGive();
    showNotice();
    showCoupon();
    showReach();
}

/** The header around the page: where in the menu it is, which world it shows, and who looks at it. */
function showFrame() {
    showMe();
    if (me === null) {
        return;
    }
    const current = now.page === "user" ? "users" : now.page;
    for (const node of $$("#menu [data-page]")) {
        // The menu stays in the world that is in view.
        node.setAttribute("href", addressOf(node.dataset.page));
        node.toggleAttribute("aria-current", node.dataset.page === current);
        if (node.dataset.page === current) {
            node.setAttribute("aria-current", "page");
        }
    }
    for (const group of $$("#menu .group")) {
        group.classList.toggle("here", Boolean($("[aria-current]", group)));
    }
    $("#scope").textContent = now.scope === null ? "모든 월드" : world().name;
    $("#scope").parentElement.hidden = worlds.length === 1;
}
function closeAll() {
    openGroup(null);
    openMenu(false);
    openWorlds(false);
    openMe(false);
    $("#found").hidden = true;
}

$("#menu").innerHTML = MENU.map(([title, pages]) => {
    const links = pages.map(([key, label]) => `<a data-page="${key}">${label}</a>`).join("");
    return `<div class="group">${title ? `<button type="button" aria-expanded="false">${title}</button><div class="sub">${links}</div>` : links}</div>`;
}).join("");
function openGroup(opened) {
    for (const group of $$("#menu .group")) {
        group.classList.toggle("open", group === opened);
        $("button", group)?.setAttribute("aria-expanded", group === opened);
    }
}
function openMenu(open) {
    $("#menu").classList.toggle("open", open);
    $("#menu-open").setAttribute("aria-expanded", open);
}
for (const group of $$("#menu .group")) {
    group.onpointerenter = ({ pointerType }) => pointerType === "mouse" && openGroup(group);
    group.onpointerleave = ({ pointerType }) => pointerType === "mouse" && openGroup(null);
    group.onfocusout = ({ relatedTarget }) =>
        !group.contains(relatedTarget) && !group.matches(":hover") && openGroup(null);
    // A mouse has opened the group by coming over it, so only a touch or a key toggles it.
    const button = $("button", group);
    if (button !== null) {
        button.onclick = ({ pointerType }) =>
            openGroup(pointerType !== "mouse" && group.classList.contains("open") ? null : group);
    }
}
$("#menu-open").onclick = () => openMenu(!$("#menu").classList.contains("open"));
$("#scope").onclick = () => openWorlds($("#worlds").hidden);
$("#worlds-text").oninput = showWorlds;
$("#worlds-text").onkeydown = (event) => {
    if (event.key === "Enter") {
        $("#worlds-list a")?.click();
    }
};
$("#find-text").oninput = showFound;
$("#find").onsubmit = (event) => {
    event.preventDefault();
    const text = $("#find-text").value.trim();
    if (text) {
        location.hash = addressOf("users", { q: text }, null);
    }
};
$("#theme").onclick = () => {
    const theme = document.documentElement.dataset.theme === "dark" ? "light" : "dark";
    setTheme(theme);
    localStorage.setItem(THEME, theme);
};

function filter(key, value) {
    location.hash = addressOf(...here({ [key]: value, page: "" }));
}
document.addEventListener("click", ({ target }) => {
    if (!target.closest("#scope, #worlds")) {
        openWorlds(false);
    }
    if (!target.closest(".top")) {
        openMenu(false);
    }
    if (!target.closest("#find")) {
        $("#found").hidden = true;
    }
    for (const field of $$("[data-picker]")) {
        if (!field.contains(target)) {
            $(".panel", field).hidden = true;
        }
    }
    const button = target.closest("button");
    if (button === null) {
        const row = target.closest("tr[data-go]");
        if (row !== null && !target.closest("a") && getSelection().isCollapsed) {
            location.hash = row.dataset.go;
        }
        return;
    }
    const { dataset } = button;
    if (dataset.pick || dataset.pose) {
        for (const each of button.parentElement.children) {
            each.setAttribute("aria-pressed", each === button);
        }
    }
    if (dataset.pick) {
        ({ give: showGive, notice: showNotice, coupons: showCoupon })[button.form.dataset.send]();
    }
    if (dataset.pose) {
        const canvas = $("[data-stage]", button.closest(".stage"));
        Art.stage(canvas, looks.get(canvas.dataset.stage), dataset.pose).catch((error) => console.warn(error));
    }
    if (dataset.filter) {
        filter(dataset.filter, dataset.value);
    }
    if (dataset.ask) {
        confirmWith(ASKS[dataset.ask](dataset));
    }
    if (dataset.choose) {
        choose(button);
    }
    if (dataset.worlds) {
        for (const box of $$("[name=world]")) {
            box.checked = dataset.worlds === "all";
        }
        showReach();
    }
    if ("unsupported" in dataset) {
        say(UNSUPPORTED);
    }
    if ("again" in dataset) {
        start();
    }
    if ("close" in dataset) {
        $("#ask").close();
    }
});
document.addEventListener("keydown", (event) => {
    const field = event.target.closest?.("[data-picker]");
    if (field && event.key === "Enter" && event.target.type === "search") {
        event.preventDefault();
        $(".panel:not([hidden]) button", field)?.click();
    }
    if (event.key === "Escape") {
        if (!$("#worlds").hidden) {
            $("#scope").focus();
        }
        closeAll();
        for (const panel of $$("[data-picker] .panel")) {
            panel.hidden = true;
        }
    }
});
document.addEventListener("input", ({ target }) => {
    if (target.type === "search" && target.closest("[data-picker]")) {
        showPicks(target.closest("[data-picker]"));
    }
    if (target.form?.dataset.send === "give") {
        // The people of before may not be given what the form says now.
        giving.people = [];
        clearTimeout(target.form.waiting);
        target.form.waiting = setTimeout(findTargets, 250);
    }
    if (target.form?.dataset.send === "notice") {
        showNotice();
    }
    if (target.name === "world") {
        showReach();
    }
});
document.addEventListener("change", ({ target }) => {
    if (target.dataset.filter) {
        filter(target.dataset.filter, target.value);
    }
});
document.addEventListener("submit", async (event) => {
    const form = event.target;
    const kind = form.dataset.send;
    if (!kind) {
        return;
    }
    event.preventDefault();
    if ($("[name=world]", form) && reached().length === 0) {
        say("월드를 골라 주세요.");
        return;
    }
    try {
        if (kind === "give" && giving.people.length === 0) {
            clearTimeout(form.waiting);
            await findTargets();
        }
        confirmWith(SENDS[kind](form));
    } catch (error) {
        if (!(error instanceof Refused)) {
            throw error;
        }
        say(error.message);
    }
});
addEventListener("hashchange", () => {
    closeAll();
    show();
});

// The home page follows the servers while someone looks at it.
setInterval(() => {
    if (
        me !== null &&
        now.page === "home" &&
        !document.hidden &&
        $$("#page :focus, .panel:not([hidden]), dialog[open]").length === 0
    ) {
        show({ quiet: true });
    }
}, 15_000);

async function start() {
    try {
        await refreshMe();
    } catch (error) {
        if (error.status !== 401) {
            $("#page").innerHTML =
                `<div class="view"><section class="card login"><p>${esc(error.message)}</p><button type="button" class="btn" data-again>다시 불러오기</button></section></div>`;
            return;
        }
        me = null;
    }
    await show();
}
start();
