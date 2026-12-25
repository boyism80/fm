const SORTS = {
    "": (a, b) => downOf(b) - downOf(a) || busyOf(b) - busyOf(a) || b.online - a.online,
    online: (a, b) => b.online - a.online,
    id: (a, b) => a.id - b.id,
};
const LEVELS = [
    ["", "모든 레벨"],
    ["1-29", "1~29"],
    ["30-69", "30~69"],
    ["70-119", "70~119"],
    ["120-200", "120~200"],
];
const COUPON_VALUES = {
    0: (one) => `캐시 ${comma(one.value)}`,
    1: (one) => `메이플포인트 ${comma(one.value)}`,
    2: (one) => esc(one.item),
    3: (one) => `${comma(one.value)}메소`,
};

const PAGES = {
    async home() {
        const [summary, users] = await Promise.all([
            get("summary", asked()),
            now.scope === null ? null : get("users", { world: now.scope, state: "online" }),
        ]);
        const channels = channelsOf(now.scope);
        const down = channels.filter(({ channel }) => !channel.alive);
        const busy = channels.filter(({ channel }) => isBusy(channel));
        const names = (list) =>
            `${list
                .slice(0, 3)
                .map(({ world: one, channel }) => `${esc(one.name)} ${channel.id + 1}`)
                .join(", ")}${list.length > 3 ? ` 외 ${list.length - 3}개` : ""}`;
        const todo = [
            down.length && [link("servers", { state: "down" }), `멈춘 채널 ${down.length}개`, names(down)],
            summary.claims && [
                link("claims"),
                `기다리는 신고 ${comma(summary.claims)}건`,
                "내용을 보고 판단해 주세요.",
            ],
            busy.length && [link("servers", { state: "busy" }), `혼잡한 채널 ${busy.length}개`, names(busy)],
            summary.failures && [
                link("failures"),
                `저장 실패 ${comma(summary.failures)}건`,
                `최근 24시간, 마지막 ${when(summary.lastFailure)}`,
            ],
            summary.blocked && [
                link("users", { state: "blocked" }),
                `제재 중인 계정 ${comma(summary.blocked)}개`,
                "모든 월드의 채팅 금지와 정지",
            ],
        ].filter(Boolean);
        const inView = worlds.filter((one) => now.scope === null || one.id === now.scope);
        const sorted = [...worlds].sort(SORTS[param("sort")] ?? SORTS[""]);
        return (
            head(
                "홈",
                worldName(now.scope),
                `<div class="row"><a class="btn" href="${link("notice")}">공지 보내기</a><a class="btn" href="${link("give")}">지급</a><a class="btn" href="${link("coupons")}">쿠폰 만들기</a></div>`,
            ) +
            `<div class="sum"><div><small>접속자</small><b>${comma(sum(inView, (one) => one.online))}</b></div><div><small>그중 캐시샵</small><b>${comma(sum(inView, (one) => one.inCashShops))}</b></div>${now.scope === null ? `<div><small>월드</small><b>${worlds.length}</b></div>` : ""}<div><small>가동 중인 채널</small><b>${channels.length - down.length} / ${channels.length}</b></div></div>` +
            card(
                "확인할 일",
                "",
                todo.length
                    ? `<div class="todo">${todo.map(([href, title, note]) => `<a href="${href}"><span class="state off"></span><div><b>${title}</b><small>${note}</small></div></a>`).join("")}</div>`
                    : `<p class="pad faint">지금은 없습니다.</p>`,
            ) +
            (now.scope === null
                ? `<section class="card"><header><h2>월드</h2>${legend}</header><div class="filters">${filterButtons(
                      "순서",
                      "sort",
                      [
                          ["", "문제 먼저"],
                          ["online", "접속자순"],
                          ["id", "월드 순서"],
                      ],
                  )}<small>칸 하나가 채널 하나입니다. 누르면 그 채널을 봅니다.</small></div>
                    <div class="worlds">${sorted.map((one) => `<div><a href="${link("home", {}, one.id)}">${esc(one.name)}</a><span class="num">${comma(one.online)}명</span><div class="strip">${one.channels.map((channel) => cellOf({ world: one, channel })).join("")}</div><span class="odd">${oddOf(one)}</span></div>`).join("")}</div></section>`
                : `<div class="cols two">${card("채널", "", tiles())}${card(
                      "접속 중인 유저",
                      `<a class="btn small" href="${link("users", { state: "online" })}">모두 보기</a>`,
                      users.rows.length
                          ? `<div class="list">${users.rows
                                .slice(0, 6)
                                .map((one) => personRow(one, `<small>${placeOf(one).replace(" · ", "<br>")}</small>`))
                                .join("")}</div>`
                          : `<p class="pad faint">접속 중인 유저가 없습니다.</p>`,
                  )}</div>`)
        );
    },

    async users() {
        const found = await get("users", asked());
        const all = now.scope === null;
        return (
            head("유저", `${worldName(now.scope)} · ${comma(found.total)}명`) +
            `<section class="card"><div class="filters">${filterText("이름 일부, 계정 ID, 번호", "q")}${filterButtons(
                "상태",
                "state",
                [
                    ["", "전체"],
                    ["online", "접속 중"],
                    ["blocked", "제재 중"],
                ],
            )}${filterSelect("레벨", "level", LEVELS)}${channelFilter()}</div>` +
            table(
                ["캐릭터", ...(all ? ["월드"] : []), "계정", "상태", "위치", "길드", ">레벨", ">메소"],
                found.rows.map(
                    (one) =>
                        `<tr data-go="${link(`user/${one.id}`)}"><td>${who(one)}</td>${all ? `<td>${worldName(one.worldId)}</td>` : ""}<td>${esc(one.loginId)}</td><td>${stateOf(one)}</td><td>${placeOf(one)}</td><td>${esc(one.guild) || `<span class="faint">없음</span>`}</td><td class="num">${one.level}</td><td class="num">${comma(one.meso)}</td></tr>`,
                ),
                "맞는 유저가 없습니다. 이름의 일부만 넣거나 필터를 줄여 보세요.",
            ) +
            pagerOf(found) +
            `</section>`
        );
    },

    async guilds() {
        const chosen = now.rest[0];
        const [found, asked1] = await Promise.all([
            get("guilds", asked()),
            chosen ? get("guild", { id: chosen }) : null,
        ]);
        const guild = asked1 ?? (found.rows.length ? await get("guild", { id: found.rows[0].id }) : null);
        const all = now.scope === null;
        const to = (one) => link(`guilds/${one.id}`, Object.fromEntries(now.params));
        return (
            head("길드", `${worldName(now.scope)} · ${comma(found.total)}개`) +
            `<div class="cols two"><section class="card"><div class="filters">${filterText("길드 이름", "q")}</div>` +
            table(
                ["길드", ...(all ? ["월드"] : []), "길드장", ">인원", ">GP"],
                found.rows.map(
                    (one) =>
                        `<tr data-go="${to(one)}"><td><a href="${to(one)}">${one.id === guild?.id ? `<b>${esc(one.name)}</b>` : esc(one.name)}</a></td>${all ? `<td>${worldName(one.worldId)}</td>` : ""}<td>${esc(one.leader)}</td><td class="num">${one.members} / ${one.capacity}</td><td class="num">${comma(one.gp)}</td></tr>`,
                ),
                "맞는 길드가 없습니다.",
            ) +
            pagerOf(found) +
            `</section>` +
            (guild
                ? card(
                      esc(guild.name),
                      "",
                      facts([
                          ["월드", worldName(guild.worldId)],
                          ["길드장", esc(guild.leader)],
                          ["연합", esc(guild.alliance) || "없음"],
                          ["GP", comma(guild.gp)],
                          ["이번 주 GP", comma(guild.weeklyGp)],
                          ["인원", `${guild.members} / ${guild.capacity}`],
                      ]) +
                          `<div class="pad part"><small>길드 공지</small><p>${esc(guild.notice) || "공지가 없습니다."}</p></div><div class="list part">${guild.people.map((one) => personRow(one, stateOf(one))).join("")}</div>`,
                  )
                : "") +
            `</div>`
        );
    },

    async ranking() {
        const note = "랭킹 서버가 하루에 한 번 계산해 둔 순위입니다.";
        if (now.scope === null) {
            return chooseWorld("랭킹", note);
        }
        const { overall, fame, guild } = await get("ranking", asked());
        const rows = (list, value) =>
            list.map(
                (one) =>
                    `<tr ${one.person ? `data-go="${link(`user/${one.subjectId}`)}"` : ""}><td class="num">${one.rank}</td><td>${one.person ? who(one.person) : esc(one.name)}</td><td class="num">${value(one)}</td></tr>`,
            );
        return (
            head("랭킹", `${worldName(now.scope)} · ${note}`) +
            `<div class="cols even">` +
            card(
                "종합",
                "",
                table(
                    [">순위", "캐릭터", ">레벨"],
                    rows(overall, (one) => one.level),
                    "아직 순위가 없습니다.",
                ),
            ) +
            `<div class="stack">` +
            card(
                "길드",
                "",
                table(
                    [">순위", "길드", ">주간 GP"],
                    guild.map(
                        (one) =>
                            `<tr data-go="${link(`guilds/${one.subjectId}`)}"><td class="num">${one.rank}</td><td>${esc(one.name)}</td><td class="num">${comma(one.value)}</td></tr>`,
                    ),
                    "아직 순위가 없습니다.",
                ),
            ) +
            card(
                "인기도",
                "",
                table(
                    [">순위", "캐릭터", ">인기도"],
                    rows(fame, (one) => comma(one.value)),
                    "아직 순위가 없습니다.",
                ),
            ) +
            `</div></div>`
        );
    },

    async coupons() {
        const found = await get("coupons", asked());
        const all = now.scope === null;
        return (
            head("쿠폰", "캐시샵에서 입력하는 쿠폰입니다. 만든 월드에서만, 한 장을 한 번만 쓸 수 있습니다.") +
            `<div class="cols two"><section class="card"><div class="filters">${filterText("코드", "code")}${filterButtons(
                "사용",
                "used",
                [
                    ["", "전체"],
                    ["no", "미사용"],
                    ["yes", "사용함"],
                ],
            )}</div>` +
            table(
                ["코드", ...(all ? ["월드"] : []), "내용", "만든 시각", "사용한 계정"],
                found.rows.map(
                    (one) =>
                        `<tr><td>${esc(one.code)}</td>${all ? `<td>${worldName(one.worldId)}</td>` : ""}<td>${COUPON_VALUES[one.kind]?.(one) ?? one.value}</td><td class="faint">${when(one.createdAt)}</td><td>${esc(one.usedBy) || `<span class="faint">미사용</span>`}</td></tr>`,
                ),
                "맞는 쿠폰이 없습니다.",
            ) +
            pagerOf(found) +
            `</section>` +
            card(
                "쿠폰 만들기",
                "",
                `<form class="pad form" data-send="coupons">${worldChecks()}<div class="field"><span>종류</span><div>${pick(
                    "종류",
                    [
                        ["nx", "캐시"],
                        ["point", "포인트"],
                        ["item", "아이템"],
                        ["meso", "메소"],
                    ],
                    "point",
                )}</div></div>
                <div id="coupon-value"></div><label class="field"><span>${worlds.length > 1 ? "월드마다 " : ""}만들 장수 (100장까지)</span><input type="number" name="count" value="1" min="1" max="100" required /></label><div class="row"><button class="btn main">쿠폰 만들기</button></div></form>`,
            ) +
            `</div>`
        );
    },

    async shops() {
        const note = "열려 있는 개인 상점과 고용상인을 그 월드의 모든 채널에서 찾습니다.";
        if (now.scope === null) {
            return chooseWorld("상점 검색", note);
        }
        const found = param("item") ? await get("shops", asked()) : null;
        const channel = param("channel");
        const rows = (found?.rows ?? []).filter((one) => channel === "" || one.channelId === Number(channel));
        return (
            head("상점 검색", `${worldName(now.scope)} · ${note}`) +
            `<section class="card"><div class="filters">${picker("items", "item", "아이템", found?.item)}${filterButtons(
                "정렬",
                "sort",
                [
                    ["", "싼 순서"],
                    ["high", "비싼 순서"],
                ],
            )}${channelFilter()}</div>` +
            table(
                ["주인", "상점", "위치", ">묶음", ">남은 묶음", ">가격", ">한 개 가격"],
                rows.map(
                    (one) =>
                        `<tr><td>${esc(one.owner)}</td><td>${esc(one.title)}</td><td>${one.channelId + 1}채널 · ${esc(one.map)}</td><td class="num">${one.perBundle}개</td><td class="num">${one.bundles}</td><td class="num">${comma(one.price)}</td><td class="num">${comma(Math.round(one.price / Math.max(1, one.perBundle)))}</td></tr>`,
                ),
                found ? "이 아이템을 파는 곳이 없습니다." : "찾을 아이템을 고르세요.",
            ) +
            `</section>`
        );
    },

    async notice() {
        return (
            head("공지", "보내는 즉시 접속 중인 유저에게 보입니다.") +
            `<div class="cols even">` +
            card(
                "공지 쓰기",
                "",
                `<form class="pad form" data-send="notice">${worldChecks()}
                <div class="field"><span>채널</span><div class="row"><span>모든 채널</span><button type="button" class="btn small" data-unsupported>채널 고르기</button></div></div>
                <div class="field"><span>보이는 방식</span><div>${pick(
                    "보이는 방식",
                    [
                        ["scroll", "위쪽 흐름"],
                        ["popup", "알림창"],
                        ["chat", "채팅창"],
                    ],
                    "scroll",
                )}<small class="line">위쪽 흐름은 지우거나 게임을 다시 켤 때까지 남습니다.</small></div></div>
                <label class="field"><span>내용 (200자까지)</span><textarea name="message" rows="4" maxlength="200" required></textarea></label>
                <div class="row"><button class="btn main">공지 보내기</button><button type="button" class="btn" data-ask="endNotice">흐름 공지 지우기</button><small id="notice-total"></small></div></form>`,
            ) +
            card(
                "게임에서 보이는 모습",
                "",
                `<div class="pad"><div class="screen"><p id="notice-shown" class="scroll-text"></p></div></div>`,
            ) +
            `</div>` +
            card("보낸 공지", "", unsupported)
        );
    },

    async npcs() {
        const note = "유저의 모습을 본뜬 NPC입니다. 외형을 다시 가져오거나 지울 수 있습니다.";
        if (now.scope === null) {
            return chooseWorld("플레이어 NPC", note);
        }
        const list = await get("npcs", asked());
        const cards = list.map(
            (one) =>
                `<section class="card">${stage(`npc-${one.npcId}`, one.name, one.look)}<div class="pad form"><div><a href="${link(`user/${one.characterId}`)}"><b>${esc(one.name)}</b></a><small class="line">${esc(one.map)}</small></div><div class="row"><button type="button" class="btn small" data-ask="npcLook" data-id="${one.npcId}" data-name="${esc(one.name)}">외형 갱신</button><button type="button" class="btn small bad" data-ask="npcRemove" data-id="${one.npcId}" data-name="${esc(one.name)}">지우기</button></div></div></section>`,
        );
        return (
            head("플레이어 NPC", `${worldName(now.scope)} · ${note}`) +
            (cards.length
                ? `<div class="npcs">${cards.join("")}</div>`
                : `<section class="card"><p class="pad faint">플레이어 NPC가 없습니다.</p></section>`)
        );
    },

    async servers() {
        const state = param("state");
        const all = now.scope === null;
        const every = channelsOf(now.scope);
        const list = every.filter(({ channel }) => !state || (state === "down" ? !channel.alive : isBusy(channel)));
        const count = (test) => every.filter(({ channel }) => test(channel)).length;
        const filters = filterButtons("상태", "state", [
            ["", `전체 ${every.length}`],
            ["down", `멈춤 ${count((channel) => !channel.alive)}`],
            ["busy", `혼잡 ${count(isBusy)}`],
        ]);
        const title = head(
            "채널",
            all
                ? "모든 월드의 채널입니다. 월드를 고르면 채널 하나하나와 서버 시간을 다룹니다."
                : `${worldName(now.scope)} · 채널 ${every.length}개`,
        );
        if (all) {
            const size = 25;
            const page = Math.min(Math.max(1, Number(param("page")) || 1), Math.max(1, Math.ceil(list.length / size)));
            const rows = list.slice((page - 1) * size, page * size);
            return (
                title +
                `<section class="card"><div class="filters">${filters}</div>` +
                table(
                    ["월드", "채널", "상태", ">접속자", "차지한 비율"],
                    rows.map(
                        ({ world: one, channel }) =>
                            `<tr data-go="${link("servers", { channel: channel.id }, one.id)}"><td>${esc(one.name)}</td><td><a href="${link("servers", { channel: channel.id }, one.id)}">${channel.id + 1}채널</a></td><td>${channelState(channel)}</td><td class="num">${comma(channel.online)} / ${comma(channel.max)}</td><td class="wide">${barOf(channel)}</td></tr>`,
                    ),
                    "그런 채널이 없습니다.",
                ) +
                pagerOf({ total: list.length, page, size, rows }) +
                `</section>`
            );
        }
        const about = world().channels.find((one) => String(one.id) === param("channel")) ?? world().channels[0];
        return (
            title +
            `<div class="cols two"><section class="card"><div class="filters">${filters}</div>${tiles(list, about.id)}</section><div class="stack">` +
            card(
                `${about.id + 1}채널`,
                channelState(about),
                facts([
                    ["접속자", `${comma(about.online)} / ${comma(about.max)}`],
                    ["채널 번호", about.id],
                ]) +
                    `<div class="pad row part"><a class="btn" href="${link("users", { channel: about.id, state: "online" })}">접속 중인 유저</a></div>`,
            ) +
            card(
                "서버 시간",
                "",
                `<form class="pad form" data-send="time"><label class="field"><span>${worldName(now.scope)}의 모든 채널에서 바꿀 시간</span><input type="datetime-local" name="datetime" value="${dayOf(new Date())}T${clockOf(new Date())}" required /></label><div class="row"><button class="btn">시간 바꾸기</button><button type="button" class="btn" data-ask="realTime">실제 시간으로</button></div></form>`,
            ) +
            card(
                "전체 저장",
                "",
                `<div class="pad row"><button type="button" class="btn" data-unsupported>${worldName(now.scope)} 전체 저장</button></div>`,
            ) +
            `</div></div>`
        );
    },

    async failures() {
        const found = await get("failures", asked());
        return (
            head("저장 실패", `${worldName(now.scope)} · 데이터베이스에 쓰거나 읽지 못한 기록입니다.`) +
            `<section class="card">${table(
                ["시각", "월드", "작업", "대상", "이유"],
                found.rows.map(
                    (one) =>
                        `<tr><td class="faint">${when(one.created_at)}</td><td>${worldName(one.world_id)}</td><td>${esc(one.operation)}</td><td class="wide">${esc(one.subject.slice(0, 120))}</td><td class="wide">${esc(one.error_message.slice(0, 200))} <small>${esc(one.error_code)}</small></td></tr>`,
                ),
                "저장하지 못한 기록이 없습니다.",
            )}${pagerOf(found)}</section>`
        );
    },

    async looks() {
        return (
            head("외형 미리보기", "아이템을 골라 캐릭터에 입혀 봅니다.") +
            (me.hasArt
                ? LOOKS
                : `<section class="card"><p class="pad faint">이 서버에는 그림 자료가 없습니다.</p></section>`)
        );
    },

    async records() {
        return head("운영 기록", "") + `<section class="card">${unsupported}</section>`;
    },
};

function channelState(channel) {
    if (!channel.alive) {
        return `<span class="state off">멈춤</span>`;
    }
    return `<span class="state on">${isBusy(channel) ? "<b>혼잡</b>" : "가동 중"}</span>`;
}

function tiles(list = channelsOf(now.scope), chosen = null) {
    if (list.length === 0) {
        return `<p class="pad faint">그런 채널이 없습니다.</p>`;
    }
    const kept = now.page === "servers" ? Object.fromEntries(now.params) : {};
    return `<div class="tiles">${list.map(({ channel }) => `<a class="${channel.alive ? "" : "down"}" ${channel.id === chosen ? `aria-current="true"` : ""} href="${link("servers", { ...kept, channel: channel.id })}"><small>${channel.id + 1}채널</small><b class="${channel.alive ? "" : "bad"}">${channel.alive ? comma(channel.online) : "멈춤"}</b>${barOf(channel)}</a>`).join("")}</div>`;
}

function worldChecks() {
    if (worlds.length === 1) {
        return "";
    }
    return `<div class="field"><span class="row">월드 <button type="button" class="btn small" data-worlds="all">모두</button><button type="button" class="btn small" data-worlds="none">비우기</button><b id="worlds-chosen"></b></span><div class="checks">${worlds.map((one) => `<label><input type="checkbox" name="world" value="${one.id}" ${one.id === now.scope ? "checked" : ""} />${esc(one.name)}</label>`).join("")}</div></div>`;
}
