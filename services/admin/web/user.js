const PART_NAMES = {
    1: "모자",
    2: "얼굴 장식",
    3: "눈 장식",
    4: "귀고리",
    5: "상의",
    6: "하의",
    7: "신발",
    8: "장갑",
    9: "망토",
    10: "방패",
    11: "무기",
    12: "반지",
    13: "반지",
    14: "펫 장비",
    15: "반지",
    16: "반지",
    17: "펜던트",
    18: "탈것",
    19: "안장",
    21: "훈장",
    22: "벨트",
};
const BAGS = [
    [1, "장비"],
    [2, "소비"],
    [3, "설치"],
    [4, "기타"],
    [5, "캐시"],
];

const TABS = {
    async overview(one) {
        const { stats } = one;
        return `<div class="cols even">${card(
            "능력치",
            "",
            facts([
                ["STR", stats.str],
                ["DEX", stats.dex],
                ["INT", stats.int],
                ["LUK", stats.luk],
                ["HP", `${comma(stats.hp)} / ${comma(stats.maxHp)}`],
                ["MP", `${comma(stats.mp)} / ${comma(stats.maxMp)}`],
                ["경험치", comma(stats.exp)],
                ["남은 AP", stats.ap],
                ["남은 SP", stats.sp],
            ]),
        )}${card("이 유저에게 한 일", "", unsupported)}</div>`;
    },

    async items(one) {
        const { items, slotLimits } = await get("user/items", { id: one.id });
        const worn = items.filter((item) => item.slot < 0);
        const partOf = ({ slot }) =>
            slot < -100 ? `${PART_NAMES[-slot - 100] ?? "장비"} · 캐시` : (PART_NAMES[-slot] ?? "장비");
        const bag = ([type, label]) => {
            const list = items.filter((item) => item.type === type && item.slot > 0);
            const room = slotLimits[type - 1]
                ? `<small>${list.length} / ${slotLimits[type - 1]}칸</small>`
                : `<small>${list.length}칸</small>`;
            return card(
                `${label} 아이템`,
                room,
                list.length
                    ? `<div class="list bag">${list.map((item) => `<div>${esc(item.name)}<span class="end">${comma(item.count)}개</span></div>`).join("")}</div>`
                    : `<p class="pad faint">비어 있습니다.</p>`,
            );
        };
        return (
            card(
                "착용 장비",
                "",
                worn.length
                    ? `<div class="gear pad">${worn.map((item) => `<div><span class="icon" data-icon="${item.itemId}"></span><div><b>${esc(item.name)}</b><small>${partOf(item)}</small></div></div>`).join("")}</div>`
                    : `<p class="pad faint">착용한 장비가 없습니다.</p>`,
            ) + `<div class="cols even">${BAGS.map(bag).join("")}</div>`
        );
    },

    async growth(one) {
        const { skills, quests } = await get("user/growth", { id: one.id });
        return `<div class="cols even">${card(
            "스킬",
            `<small>${skills.length}개</small>`,
            table(
                ["스킬", ">레벨"],
                skills.map(
                    (skill) =>
                        `<tr><td>${esc(skill.name)}</td><td class="num">${skill.level}${skill.master ? ` / ${skill.master}` : ""}</td></tr>`,
                ),
                "배운 스킬이 없습니다.",
            ),
        )}${card(
            "퀘스트",
            `<small>${quests.length}개</small>`,
            table(
                ["퀘스트", "상태"],
                quests.map(
                    (quest) =>
                        `<tr><td class="wide">${esc(quest.name)}</td><td>${quest.started ? `<span class="live">진행 중</span>` : "완료"}</td></tr>`,
                ),
                "받은 퀘스트가 없습니다.",
            ),
        )}</div>`;
    },

    async social(one) {
        const social = await get("user/social", { id: one.id });
        const { buddies } = social;
        const room = social.buddyCapacity ? ` / ${social.buddyCapacity}` : "";
        return `<div class="cols even">${card("친구", `<small>${buddies.length}${room}명</small>`, buddies.length ? `<div class="list">${buddies.map((each) => personRow(each, stateOf(each))).join("")}</div>` : `<p class="pad faint">친구가 없습니다.</p>`)}${card(
            "소속",
            "",
            facts([
                ["길드", one.guildId ? `<a href="${link(`guilds/${one.guildId}`)}">${esc(one.guild)}</a>` : "없음"],
                ["파티", social.inParty ? "있음" : "없음"],
                ["결혼", esc(social.partner) || "미혼"],
                ["패밀리", social.juniors ? `주니어 ${social.juniors}명` : "주니어 없음"],
            ]),
        )}</div>`;
    },

    async cash(one) {
        const cash = await get("user/cash", { id: one.id });
        const said = (item) => `${esc(item.name)}${item.count > 1 ? ` ${comma(item.count)}개` : ""}`;
        const parcel = (each) => {
            const given = [each.item && said(each.item), each.meso > 0 && `${comma(each.meso)}메소`]
                .filter(Boolean)
                .join(", ");
            return `<div><div><b>${given || "편지"}</b><small class="line">${esc(each.sender)}${each.message ? ` · ${esc(each.message)}` : ""}</small></div><small class="end">${when(each.sentAt)}<br>받지 않음</small></div>`;
        };
        return `<div class="cols even">${card(
            "캐시",
            "",
            facts([
                ["캐시", comma(cash.nxCash)],
                ["메이플포인트", comma(cash.maplePoint)],
            ]) +
                (cash.items.length
                    ? `<div class="list part">${cash.items.map((item) => `<div>${item ? said(item) : "알 수 없는 아이템"}<small class="end">보관함</small></div>`).join("")}</div>`
                    : `<p class="pad part faint">캐시 보관함이 비어 있습니다.</p>`),
        )}${card("받지 않은 택배", `<small>${cash.parcels.length}개</small>`, cash.parcels.length ? `<div class="list">${cash.parcels.map(parcel).join("")}</div>` : `<p class="pad faint">받지 않은 택배가 없습니다.</p>`)}</div>`;
    },

    async account(one) {
        const account = await get("user/account", { id: one.id });
        const mine = account.id === me.accountId;
        return `<div class="cols even">${card(
            "계정",
            "",
            facts([
                ["로그인 ID", esc(account.loginId)],
                ["계정 번호", account.id],
                ["권한", account.isAdmin ? "admin" : "일반 유저"],
                ["2차 비밀번호", account.hasSecondPassword ? "설정함" : "없음"],
                ["캐릭터 칸", account.slots ?? "기본"],
                ["가입", when(account.createdAt)],
            ]) +
                `<div class="pad row part"><button type="button" class="btn" data-unsupported>2차 비밀번호 지우기</button><button type="button" class="btn" data-ask="${account.isAdmin ? "dismiss" : "admit"}" data-name="${esc(account.loginId)}" ${mine ? "disabled" : ""}>${account.isAdmin ? "admin 권한 빼기" : "admin 권한 주기"}</button></div>`,
        )}${card("같은 계정의 캐릭터", `<small>${account.characters.length}명</small>`, `<div class="list">${account.characters.map((each) => personRow(each, worldName(each.worldId))).join("")}</div>`)}</div>`;
    },
};
const TAB_NAMES = [
    ["overview", "개요"],
    ["items", "아이템"],
    ["growth", "스킬과 퀘스트"],
    ["social", "관계"],
    ["cash", "캐시와 택배"],
    ["account", "계정"],
];
const POSES = [
    ["stand", "서기"],
    ["walk", "걷기"],
    ["attack", "공격"],
    ["sit", "앉기"],
];

/** What is asked before something is changed: the words of the dialog, and what a yes does. */
const ASKS = {
    mute: ({ id, name }) => ({
        title: `${name}의 채팅을 금지할까요?`,
        content: `<p class="faint">이 계정의 모든 캐릭터에 적용되고, 접속 중이면 바로 막힙니다.</p><label class="field"><span>기간</span><select name="days">${[1, 3, 7, 30].map((days) => `<option value="${days}">${days}일</option>`).join("")}</select></label>`,
        label: "채팅 금지",
        run: (form) => post("mute", { characterId: Number(id), days: Number(form.days.value) }),
        done: "채팅을 금지했습니다.",
    }),
    unmute: ({ id, name }) => ({
        title: `${name}의 채팅 금지를 풀까요?`,
        label: "금지 해제",
        run: () => post("mute", { characterId: Number(id), days: 0 }),
        done: "채팅 금지를 풀었습니다.",
    }),
    ban: ({ id, name }) => ({
        title: `${name}의 계정을 정지할까요?`,
        content: `<p class="faint">이 계정의 모든 캐릭터가 다음 로그인부터 접속할 수 없습니다. 기한을 두거나 정지를 풀거나 접속을 끊는 것은 현재 지원하지 않습니다.</p><label class="field"><span>이유</span><input type="text" name="reason" maxlength="200" required /></label>`,
        label: "계정 정지",
        bad: true,
        run: (form) => post("ban", { characterId: Number(id), reason: form.reason.value }),
        done: "계정을 정지했습니다.",
    }),
    npcLook: ({ id, name }) => ({
        title: `${name} NPC의 외형을 다시 가져올까요?`,
        content: `<p class="faint">캐릭터의 지금 모습으로 바뀝니다.</p>`,
        label: "외형 갱신",
        run: () => post("npc/look", { worldId: now.scope, npcId: Number(id) }),
        done: "외형을 다시 가져왔습니다.",
    }),
    npcRemove: ({ id, name }) => ({
        title: `${name} NPC를 지울까요?`,
        content: `<p class="faint">이 월드의 모든 채널에서 사라집니다.</p>`,
        label: "지우기",
        bad: true,
        run: () => post("npc/remove", { worldId: now.scope, npcId: Number(id) }),
        done: "NPC를 지웠습니다.",
    }),
    realTime: () => ({
        title: `${worldOf(now.scope).name}의 서버 시간을 실제 시간으로 되돌릴까요?`,
        label: "실제 시간으로",
        run: () => post("time", { worldId: now.scope, reset: true }),
        done: "실제 시간으로 되돌렸습니다.",
    }),
};

PAGES.user = async () => {
    const [id, tab = "overview"] = now.rest;
    const one = await get("user", { id });
    const blocked = one.banned
        ? `<div class="alert"><b>계정 정지 중</b>${one.banReason ? ` · ${esc(one.banReason)}` : ""}</div>`
        : one.mutedUntil
          ? `<div class="alert"><b>채팅 금지 중</b> · ${when(one.mutedUntil)}까지</div>`
          : "";
    const about = `data-id="${one.id}" data-name="${esc(one.name)}"`;
    const mute = one.mutedUntil
        ? `<button type="button" class="btn" data-ask="unmute" ${about}>채팅 금지 해제</button>`
        : `<button type="button" class="btn" data-ask="mute" ${about}>채팅 금지</button>`;
    const ban = one.banned
        ? `<button type="button" class="btn" data-unsupported>정지 해제</button>`
        : `<button type="button" class="btn bad" data-ask="ban" ${about} ${one.accountId === me.accountId ? "disabled" : ""}>계정 정지</button>`;
    const content = await (TABS[tab] ?? TABS.overview)(one);
    return (
        blocked +
        `<section class="card person"><div class="stage">${stage(one.id, one.name, one.look)}<div class="row" role="group" aria-label="자세">${POSES.map(([pose, label], index) => `<button type="button" data-pose="${pose}" aria-pressed="${index === 0}">${label}</button>`).join("")}</div></div>
        <div class="about"><div class="head"><div><h1>${esc(one.name)}</h1><p>${worldName(one.worldId)} · Lv.${one.level} ${classOf(one.classId)} · ${placeOf(one)}</p></div>${stateOf(one)}</div>
        <dl><div><dt>메소</dt><dd>${comma(one.meso)}</dd></div><div><dt>인기도</dt><dd>${one.fame}</dd></div><div><dt>길드</dt><dd>${esc(one.guild) || "없음"}</dd></div><div><dt>계정</dt><dd>${esc(one.loginId)}</dd></div><div><dt>마지막 저장</dt><dd>${when(one.savedAt)}</dd></div><div><dt>저장된 맵</dt><dd>${esc(one.map)}</dd></div></dl>
        <div class="row"><a class="btn main" href="${link("give", { to: one.name })}">지급</a>${mute}${ban}</div></div></section>` +
        `<nav class="tabs" aria-label="유저 상세">${TAB_NAMES.map(([key, label]) => `<a href="${link(`user/${one.id}/${key}`)}" ${key === tab ? `aria-current="page"` : ""}>${label}</a>`).join("")}</nav>` +
        content
    );
};
