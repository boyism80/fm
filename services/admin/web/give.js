const GIVES = {
    item: {
        fields: () =>
            `<div class="cols even close">${picker("items", "itemId", "아이템")}<label class="field"><span>개수</span><input type="number" name="count" value="1" min="1" required /></label></div>`,
        length: 200,
    },
    meso: {
        fields: () =>
            `<label class="field"><span>메소</span><input type="number" name="amount" min="1" max="2147483647" required /></label>`,
        length: 200,
    },
    gift: { fields: () => picker("commodities", "sn", "캐시샵 상품"), length: 73, required: true },
    cash: {
        fields: () =>
            `<div class="cols even close"><label class="field"><span>종류</span><select name="currency"><option value="point">메이플포인트</option><option value="nx">캐시</option></select></label><label class="field"><span>금액</span><input type="number" name="amount" min="1" max="2147483647" required /></label></div>`,
    },
};

/**
 * Who the form would give to. Each comes with an id that the gift is sent under, so sending again after a failure gives
 * nothing twice. They are looked up anew, with new ids, as soon as anything in the form changes.
 */
const giving = { people: [], missing: [], asking: 0 };
const giveForm = () => $("[data-send=give]");
const giveKind = () => picked(giveForm());

PAGES.give = async () => {
    const { main } = me;
    const sender = main
        ? `${face(main)}<div><b>${esc(main.name)}</b><small>${worldName(main.worldId)} · 대표 캐릭터</small></div>`
        : `<div class="bad">대표 캐릭터를 정해야 보낼 수 있습니다.</div>`;
    return (
        head(
            "지급",
            "로그인한 계정의 대표 캐릭터가 보낸 사람이 됩니다. 받는 캐릭터 이름은 모든 월드에서 하나뿐이라 월드를 고르지 않아도 됩니다.",
        ) +
        `<div class="cols two">` +
        card(
            "보낼 것",
            "",
            `<form class="pad form" data-send="give">
            <label class="field"><span>받는 캐릭터 (쉼표나 줄바꿈으로 100명까지)</span><textarea name="target" rows="3" required>${esc(param("to"))}</textarea></label>
            <div class="field"><span>방법</span><div>${pick(
                "방법",
                [
                    ["item", "아이템 택배"],
                    ["meso", "메소 택배"],
                    ["gift", "캐시샵 선물"],
                    ["cash", "캐시 충전"],
                ],
                "item",
            )}</div></div>
            <div class="field" id="give-sender"><span>보낸 사람</span><div class="sender">${sender}<a class="btn small" href="${link("me")}">바꾸기</a></div></div>
            <div id="give-fields"></div>
            <label class="field" id="give-note"><span></span><textarea name="message" rows="2"></textarea></label>
            <div class="row"><button class="btn main">지급</button></div></form>`,
        ) +
        `<div class="stack">${card("받는 유저", `<small id="give-total"></small>`, `<div class="list" id="give-target"></div>`)}${card("받는 유저에게 보이는 모습", "", `<div class="pad seen" id="give-seen"></div>`)}</div>` +
        `</div>`
    );
};

/** Shows the fields of the chosen way to give, and what the receiver sees of it. */
function showGive() {
    const form = giveForm();
    if (form === null) {
        return;
    }
    const kind = giveKind();
    const { fields, length, required } = GIVES[kind];
    const isCash = kind === "cash";
    $("#give-fields").innerHTML = fields();
    $("#give-note").hidden = $("#give-sender").hidden = isCash;
    form.message.required = Boolean(required);
    if (length) {
        form.message.maxLength = length;
        $("#give-note > span").textContent = `함께 적을 말 (${length}자까지${required ? "" : ", 비워도 됨"})`;
    }
    $("button.main", form).disabled = !isCash && me.main === null;
    const name = esc(me.main?.name) || "대표 캐릭터";
    const parcel = `<b>택배</b><small>보낸 사람</small><strong>${name}</strong>`;
    const says = {
        item: parcel,
        meso: parcel,
        gift: `<b>채팅창</b><strong>${name}님이 캐시샵 선물을 보냈습니다. 캐시샵 보관함을 확인하세요.</strong>`,
        cash: `<b>알림 없음</b><small>캐시는 보낸 사람 없이 계정에 바로 더해집니다.</small>`,
    };
    $("#give-seen").innerHTML = says[kind];
    findTargets();
}

async function findTargets() {
    const form = giveForm();
    if (form === null) {
        return;
    }
    const names = [
        ...new Set(
            form.target.value
                .split(/[,\n]/)
                .map((name) => name.trim())
                .filter(Boolean),
        ),
    ];
    const asking = ++giving.asking;
    giving.people = [];
    giving.missing = names;
    let wrong = "";
    try {
        const people = names.length ? await get("people", { names: names.join(",") }) : [];
        if (asking !== giving.asking) {
            return;
        }
        const found = new Set(people.map((one) => one.name.toLowerCase()));
        giving.people = people;
        giving.missing = names.filter((name) => !found.has(name.toLowerCase()));
    } catch (error) {
        wrong = error.message;
    }
    if (asking === giving.asking && giveForm() !== null) {
        showTargets(wrong);
    }
}
function showTargets(wrong = "") {
    const { people, missing } = giving;
    $("#give-total").textContent = `${people.length}명`;
    const said =
        wrong || (missing.length ? `찾지 못한 이름 ${missing.length}개: ${missing.slice(0, 5).join(", ")}` : "");
    $("#give-target").innerHTML =
        (said ? `<div class="bad">${esc(said)}</div>` : "") +
        people
            .slice(0, 8)
            .map((one) => personRow(one, `<small>${worldName(one.worldId)}<br>${placeOf(one)}</small>`))
            .join("") +
        (people.length > 8 ? `<div class="faint">외 ${people.length - 8}명</div>` : "") +
        (people.length || said ? "" : `<div class="faint">받는 캐릭터를 적어 주세요.</div>`);
    drawAll($("#give-target"));
}

/** What the form gives, or a refusal that says what is still missing. */
function givenOf(form) {
    const kind = giveKind();
    const number = (name) => Number(form[name].value);
    const chosen = (name) => {
        if (form[name].value === "") {
            throw new Refused("목록에서 아이템을 골라 주세요.");
        }
        return number(name);
    };
    const message = form.message.value;
    const given = {
        item: () => ({ itemId: chosen("itemId"), count: number("count"), message }),
        meso: () => ({ amount: number("amount"), message }),
        gift: () => ({ sn: chosen("sn"), message }),
        cash: () => ({ amount: number("amount"), currency: form.currency.value }),
    };
    return { kind, ...given[kind]() };
}
function saidOf(form, { kind, amount, count, currency }) {
    const name = $("[data-picker] input[type=search]", form)?.value;
    const said = {
        item: () => `${name} ${comma(count)}개`,
        meso: () => `${comma(amount)}메소`,
        gift: () => name,
        cash: () => `${currency === "nx" ? "캐시" : "메이플포인트"} ${comma(amount)}`,
    };
    return said[kind]();
}

function askGive(form) {
    const { people, missing } = giving;
    if (missing.length > 0 || people.length === 0) {
        throw new Refused(missing.length > 0 ? "찾지 못한 이름을 고치거나 빼 주세요." : "받는 캐릭터를 적어 주세요.");
    }
    const given = givenOf(form);
    const names = people
        .slice(0, 3)
        .map((one) => one.name)
        .join(", ");
    return {
        title: `${comma(people.length)}명에게 지급할까요?`,
        content: `<dl><div><dt>보낼 것</dt><dd>${esc(saidOf(form, given))}</dd></div><div><dt>받는 유저</dt><dd>${esc(names)}${people.length > 3 ? ` 외 ${people.length - 3}명` : ""}</dd></div>${given.kind === "cash" ? "" : `<div><dt>보낸 사람</dt><dd>${esc(me.main.name)}</dd></div>`}</dl>`,
        label: "지급",
        run: () => post("give", { ...given, targets: people.map(({ id, requestId }) => ({ id, requestId })) }),
        after(outcomes) {
            const failed = outcomes.filter((one) => one.error !== null);
            if (failed.length === 0) {
                say(`${comma(outcomes.length)}명에게 지급했습니다.`);
                form.reset();
                form.target.value = "";
                showGive();
                return;
            }
            // Those that failed keep their ids, for another try with the same content.
            const names = new Set(failed.map((one) => one.name));
            giving.people = people.filter((one) => names.has(one.name));
            form.target.value = giving.people.map((one) => one.name).join(", ");
            showTargets();
            tell(
                `${outcomes.length}명 중 ${failed.length}명에게 지급하지 못했습니다`,
                `<div class="list">${failed.map((one) => `<div><div><b>${esc(one.name)}</b><small class="line">${esc(one.error)}</small></div></div>`).join("")}</div><p class="faint">받는 캐릭터에는 실패한 유저만 남겨 두었습니다.</p>`,
            );
        },
    };
}
