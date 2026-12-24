PAGES.login =
    async () => `<section class="card login"><img src="fm.ico" alt="" width="64" height="64" /><h1>FM 운영툴</h1>
    <form class="form" data-login><p class="bad" role="alert" id="login-wrong" hidden></p>
    <label class="field"><span>로그인 ID</span><input type="text" name="loginId" required autocomplete="username" /></label>
    <label class="field"><span>비밀번호</span><input type="password" name="password" required autocomplete="current-password" /></label>
    <button class="btn main">로그인</button></form>
    <p class="faint">admin 권한이 있는 게임 계정만 들어올 수 있습니다.</p></section>`;

PAGES.me = async () => {
    const isMain = (one) => one.id === me.main?.id;
    return (
        head("대표 캐릭터", `${esc(me.loginId)} 계정이 보내는 택배와 선물에 보낸 사람으로 적힙니다.`) +
        card(
            "내 캐릭터",
            "",
            me.characters.length
                ? `<div class="list">${me.characters.map((one) => `<div>${face(one)}<div><b>${esc(one.name)}</b><small class="line">${worldName(one.worldId)} · Lv.${one.level} ${classOf(one.classId)}</small></div><span class="end">${isMain(one) ? `<span class="state on">대표 캐릭터</span>` : `<button type="button" class="btn small" data-main="${one.id}">대표로 정하기</button>`}</span></div>`).join("")}</div>`
                : `<p class="pad faint">이 계정에는 캐릭터가 없습니다. 게임에서 캐릭터를 만들면 여기에서 고를 수 있습니다.</p>`,
        )
    );
};

PAGES.operators = async () => {
    const found = await get("operators", asked());
    return (
        head(
            "운영자",
            "admin 권한이 있는 계정만 운영툴에 들어올 수 있습니다. 권한을 빼면 열려 있던 화면도 바로 막힙니다.",
            `<button type="button" class="btn" data-ask="admit">운영자 추가</button>`,
        ) +
        `<section class="card"><div class="filters">${filterText("로그인 ID", "q")}<small>${comma(found.total)}개 계정</small></div>${table(
            ["로그인 ID", "대표 캐릭터", "가입", ""],
            found.rows.map(
                (one) =>
                    `<tr><td>${esc(one.loginId)}</td><td>${one.main ? who(one.main) : `<span class="faint">정하지 않음</span>`}</td><td class="faint">${when(one.createdAt)}</td><td class="num">${one.accountId === me.accountId ? `<span class="faint">나</span>` : `<button type="button" class="btn small bad" data-ask="dismiss" data-name="${esc(one.loginId)}">권한 빼기</button>`}</td></tr>`,
            ),
            "맞는 계정이 없습니다.",
        )}${pagerOf(found)}</section>`
    );
};

Object.assign(ASKS, {
    admit: ({ name = "" }) => ({
        title: "admin 권한을 줄까요?",
        content: `<label class="field"><span>로그인 ID</span><input type="text" name="loginId" value="${esc(name)}" required autocomplete="off" /></label><p class="faint">이 계정은 운영툴에 들어올 수 있고, 게임 안에서도 다음 로그인부터 GM이 됩니다.</p>`,
        label: "권한 주기",
        run: (form) => post("role", { loginId: form.loginId.value, admin: true }),
        done: "admin 권한을 주었습니다.",
    }),
    dismiss: ({ name }) => ({
        title: `${name}의 admin 권한을 뺄까요?`,
        content: `<p class="faint">운영툴은 바로, 게임 안의 GM 기능은 다음 로그인부터 쓸 수 없습니다.</p>`,
        label: "권한 빼기",
        bad: true,
        run: () => post("role", { loginId: name, admin: false }),
        done: "admin 권한을 뺐습니다.",
    }),
});

async function refreshMe() {
    me = await get("me");
    if (me.hasArt) {
        Art.open().catch((error) => console.warn(error));
    }
}
function showMe() {
    document.body.classList.toggle("out", me === null);
    if (me === null) {
        return;
    }
    $("#me-face").innerHTML = face(me.main);
    $("#me-panel").innerHTML =
        `<div class="who">${face(me.main)}<div><b>${esc(me.main?.name) || "대표 캐릭터 없음"}</b><small>${esc(me.loginId)}</small></div></div><a href="${link("me")}">대표 캐릭터 바꾸기</a><button type="button" data-sign-out>로그아웃</button>`;
    drawAll($("#me"));
}
function openMe(open) {
    $("#me-panel").hidden = !open;
    $("#me-face").setAttribute("aria-expanded", open);
}
$("#me-face").onclick = () => openMe($("#me-panel").hidden);

document.addEventListener("submit", async (event) => {
    if (!("login" in event.target.dataset)) {
        return;
    }
    event.preventDefault();
    const form = event.target;
    const button = $("button", form);
    button.disabled = true;
    try {
        await post("login", { loginId: form.loginId.value, password: form.password.value });
        await start();
    } catch (error) {
        $("#login-wrong").textContent = error.message;
        $("#login-wrong").hidden = false;
        form.password.value = "";
        form.password.focus();
    } finally {
        button.disabled = false;
    }
});
document.addEventListener("click", async ({ target }) => {
    if (!target.closest("#me")) {
        openMe(false);
    }
    const { main, signOut } = target.closest("button")?.dataset ?? {};
    if (signOut !== undefined) {
        await post("logout").catch(() => {});
        me = null;
        show();
    }
    if (main) {
        try {
            await post("main", { characterId: Number(main) });
            await refreshMe();
            say("대표 캐릭터를 바꿨습니다.");
            show();
        } catch (error) {
            say(error.message);
        }
    }
});
