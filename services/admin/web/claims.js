const CLAIM_KINDS = {
    1: "욕설/음란글",
    2: "광고",
    3: "사기",
    5: "현금거래",
    7: "운영자 사칭",
    8: "개인정보 유출",
    9: "불법 프로그램",
};
const CLAIM_VERDICTS = [
    ["", "기다림"],
    ["done", "처리함"],
    ["false", "허위"],
];
const claimKind = (kind) => CLAIM_KINDS[kind] ?? `종류 ${kind}`;

function verdictOf(claim) {
    if (claim.verdict === 0) {
        return `<span class="state on">기다림</span>`;
    }
    const by = `<small>${esc(claim.judgedBy)} · ${when(claim.judgedAt)}</small>`;
    return `<span class="state ${claim.verdict === 2 ? "off" : "faint"}">${CLAIM_VERDICTS[claim.verdict][1]}</span> ${by}`;
}

function claimEntry(claim) {
    const about = `data-id="${claim.id}" data-name="${esc(claim.claimant)}"`;
    const chat =
        claim.chatLog === null
            ? ""
            : `<small>대화 기록 (신고한 사람의 클라이언트가 보낸 것이라 꾸며졌을 수 있습니다)</small><pre class="chat">${esc(claim.chatLog) || "비어 있습니다."}</pre>`;
    return `<article class="pad part claim"><div class="row"><b>${claimKind(claim.kind)}</b><span class="end">${verdictOf(claim)}</span></div>
        <small class="line"><a href="${link(`user/${claim.claimantId}`)}">${esc(claim.claimant)}</a> 신고 · ${when(claim.filedAt)} · ${claim.channelId + 1}채널 ${esc(claim.map)}</small>
        <p class="said">${esc(claim.description)}</p>${chat}
        <div class="row"><button type="button" class="btn small" data-ask="claimDone" ${about} ${claim.verdict === 1 ? "disabled" : ""}>처리함</button><button type="button" class="btn small bad" data-ask="claimFalse" ${about} ${claim.verdict === 2 ? "disabled" : ""}>허위 신고</button></div></article>`;
}

function claimedCard({ id, name, person, claims }) {
    const about = `data-id="${id}" data-name="${esc(name)}"`;
    const target = person
        ? `<div class="list">${personRow(person, stateOf(person))}</div><div class="pad row part"><button type="button" class="btn small" data-ask="${person.mutedUntil ? "unmute" : "mute"}" ${about}>${person.mutedUntil ? "채팅 금지 해제" : "채팅 금지"}</button><button type="button" class="btn small bad" data-ask="ban" ${about} ${person.banned || person.accountId === me.accountId ? "disabled" : ""}>계정 정지</button></div>`
        : `<p class="pad faint">지워진 캐릭터입니다.</p>`;
    return card(esc(name), `<small>${claims.length}건</small>`, target + claims.map(claimEntry).join(""));
}

PAGES.claims = async () => {
    const chosen = now.rest[0];
    const [found, asked1] = await Promise.all([
        get("claims", asked()),
        chosen ? get("claims/against", { id: chosen }) : null,
    ]);
    const first = found.rows[0];
    const against = asked1 ?? (first ? await get("claims/against", { id: first.target_character_id }) : null);
    const all = now.scope === null;
    const to = (one) => link(`claims/${one.target_character_id}`, Object.fromEntries(now.params));
    return (
        head("신고", `${worldName(now.scope)} · 신고된 캐릭터 ${comma(found.total)}명`) +
        `<div class="cols two"><section class="card"><div class="filters">${filterText("신고된 캐릭터 이름", "q")}${filterButtons("판단", "verdict", CLAIM_VERDICTS)}${filterSelect("종류", "kind", [["", "모든 종류"], ...Object.entries(CLAIM_KINDS)])}</div>` +
        table(
            ["신고된 캐릭터", ...(all ? ["월드"] : []), "종류", ">신고", ">신고한 계정", "마지막"],
            found.rows.map(
                (one) =>
                    `<tr data-go="${to(one)}"><td><a href="${to(one)}">${one.target_character_id === against?.id ? `<b>${esc(one.target_name)}</b>` : esc(one.target_name)}</a></td>${all ? `<td>${worldName(one.world_id)}</td>` : ""}<td>${one.kinds.map(claimKind).join(", ")}</td><td class="num">${comma(one.claims)}</td><td class="num">${comma(one.claimants)}</td><td class="faint">${when(one.last)}</td></tr>`,
            ),
            "맞는 신고가 없습니다.",
        ) +
        pagerOf(found) +
        `</section>${against ? claimedCard(against) : ""}</div>`
    );
};

Object.assign(ASKS, {
    claimDone: ({ id, name }) => ({
        title: `${name}의 신고를 처리한 것으로 할까요?`,
        content: `<p class="faint">신고된 캐릭터를 제재하지는 않습니다. 필요하면 채팅 금지나 계정 정지를 따로 해 주세요.</p>`,
        label: "처리함",
        run: () => post("claims/judge", { claimId: Number(id), isFalse: false }),
        done: "처리한 신고로 바꿨습니다.",
    }),
    claimFalse: ({ id, name }) => ({
        title: `${name}의 신고를 허위로 할까요?`,
        content: `<p class="faint">${esc(name)}의 계정은 30일 동안 신고할 수 없습니다.</p>`,
        label: "허위 신고",
        bad: true,
        run: () => post("claims/judge", { claimId: Number(id), isFalse: true }),
        done: "허위 신고로 바꿨습니다.",
    }),
});
