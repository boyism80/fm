local pq = require("script/integration/lib/party_quest")
local route = require("script/integration/lib/route")

local ADOBIS = 2030013
local ZAKUM_DOOR = 211042300
local ALTAR_ENTRANCE = 211042400
local DIALOG_YES_NO = 1
local DIALOG_LIST = 4
local ZAKUM_ALTAR = 280030000
local EYE_OF_FIRE = 4001017
local ZAKUM_BODY = 8800000
local ZAKUM_FINAL = 8800002
local EXPEDITION_MARK = 2083004
local HORNTAIL_ENTRANCE = 240050400
local HORNTAIL_CAVE1 = 240060000
local HORNTAIL_CAVE2 = 240060100
local HORNTAIL_CAVE3 = 240060200
local HORNTAIL_LEFT_HEAD = 8810000
local HORNTAIL_RIGHT_HEAD = 8810001
local HORNTAIL_SEAL = 2401000
local HORNTAIL_FINAL = 8810018
local HORNTAIL_BUFF = 2022108
local NINE_SPIRIT_EFFECT = 0x0B
local TEMPLE_KEEPER = 2141001
local PINKBEAN_ENTRANCE = 270050000
local PINKBEAN_TWILIGHT = 270050100
local KIRSTON = 2141000
local BEYOND_THE_RUINS = 3522
local AWAKENED = 7402
local PINKBEAN_FINAL = 8820001
local SPONGES = {
    [ZAKUM_BODY] = true,
    [HORNTAIL_FINAL] = true,
    [8820010] = true,
    [8820011] = true,
    [8820012] = true,
    [8820013] = true,
    [8820014] = true,
}
local SPARED = { [8820000] = true }
for id = 8820019, 8820027 do
    SPARED[id] = true
end

local function crew(ctx, first, count)
    local view = {}
    function view:bot(i)
        return ctx:bot(first + i)
    end
    function view:bot_count()
        return count
    end
    function view:fail(message)
        return ctx:fail(message)
    end
    function view:sleep(ms)
        return ctx:sleep(ms)
    end
    function view:hook(name, fn)
        return ctx:hook(name, fn)
    end
    function view:unhook(name)
        return ctx:unhook(name)
    end
    return view
end

local function target(bot)
    local sponge = nil
    for _, mob in ipairs(bot:mobs()) do
        if SPARED[mob.id] == nil then
            if SPONGES[mob.id] == nil then
                return mob
            end
            sponge = mob
        end
    end
    return sponge
end

local function slay(ctx, bot, final)
    local seen = false
    for _ = 1, 200 do
        seen = seen or bot:mobs(final)[1] ~= nil
        local mob = target(bot)
        if mob == nil then
            if seen then
                return true
            end
            if bot:request(resp.spawn_mob, nil, nil, 15000) == false then
                return ctx:fail(string.format("%s 처치하기 전에 몹이 더 나오지 않음 (맵 %d)", final, bot:map()))
            end
        elseif bot:kill(mob.oid) and mob.id == final then
            return true
        end
    end
    return ctx:fail(string.format("%s 처치 실패 (맵 %d)", final, bot:map()))
end

local function open(ctx, bot, npc, expected)
    local oid = pq.npc(ctx, bot, npc)
    if oid == false then
        return false
    end
    local dlg = bot:npc_click(oid)
    if dlg ~= false and dlg.text:find("현재 계신 채널에서는", 1, true) ~= nil then
        dlg = bot:dialog(true) or false
    end
    if dlg == false then
        return ctx:fail(bot:name() .. " NPC 대화 응답 없음: " .. npc)
    end
    if dlg.text:find(expected, 1, true) == nil then
        bot:dialog(false)
        return ctx:fail(bot:name() .. " 예상과 다른 대화: " .. dlg.text)
    end
    return true
end

local function ask(ctx, bot, npc, expected, selected, answer)
    if open(ctx, bot, npc, expected) == false then
        return false
    end
    local dlg = bot:dialog(true, selected)
    if dlg == nil then
        return ctx:fail(bot:name() .. " NPC 응답 없음: " .. expected)
    end
    bot:dialog(false)
    if dlg.text:find(answer, 1, true) == nil then
        return ctx:fail(bot:name() .. " 예상과 다른 대화: " .. dlg.text)
    end
    return dlg
end

local function expedite(ctx, npc, entrance, boss_map)
    local leader = ctx:bot(1)
    for i = 0, ctx:bot_count() - 1 do
        if route.travel(ctx, ctx:bot(i), entrance) == false then
            return ctx:fail("원정대 접수 맵으로 이동 실패: " .. entrance)
        end
    end
    if ask(ctx, leader, npc, "원정대장이 되시겠습니까", 0, "원정대장이 되셨습니다") == false then
        return false
    end
    if ask(ctx, ctx:bot(0), npc, "무엇을 하시겠습니까", 1, "원정대에 가입했습니다") == false then
        return false
    end
    if ask(ctx, ctx:bot(2), npc, "무엇을 하시겠습니까", 1, "원정대에 가입했습니다") == false then
        return false
    end
    if open(ctx, leader, npc, "원정대장님 무엇을") == false then
        return false
    end
    local warp = leader:request(resp.warp, req.dialog { dialog_type = DIALOG_LIST, next = true, selected = 3 },
        function(p)
            return p.character.map == boss_map
        end)
    if warp == false then
        return ctx:fail("원정대 입장 선언 뒤 보스 맵으로 이동하지 않음: " .. boss_map)
    end
    if pq.wait_map(ctx, ctx:bot(0), boss_map) == false or pq.wait_map(ctx, ctx:bot(2), boss_map) == false then
        return false
    end
    return leader
end

local function pick(ctx, bot, choice, expected, index)
    local list = bot:dialog(true, choice)
    if list == nil or list.text:find(expected, 1, true) == nil then
        return ctx:fail(bot:name() .. " 목록 대화 없음: " .. expected)
    end
    local refused = bot:dialog(true, index)
    if refused ~= nil then
        bot:dialog(false)
        return ctx:fail(bot:name() .. " 거절됨: " .. refused.text)
    end
    return true
end

local function bounce(ctx, bot)
    -- The altar entrance forbids changing channels, so the bot steps out to the door first.
    if bot:map() ~= ZAKUM_DOOR and bot:map_move(ZAKUM_DOOR) == false then
        return ctx:fail(bot:name() .. " 자쿰으로 통하는 문 앞으로 이동 실패")
    end
    if bot:transfer(1) == false then
        return ctx:fail(bot:name() .. " 채널 1 이동 실패")
    end
    if bot:transfer(0) == false then
        return ctx:fail(bot:name() .. " 채널 0 복귀 실패")
    end
    if route.travel(ctx, bot, ALTAR_ENTRANCE) == false then
        return ctx:fail(bot:name() .. " 채널 복귀 뒤 제단 입구로 이동 실패")
    end
    return true
end

local function recruit(ctx)
    local member, leader, late, waiter = ctx:bot(0), ctx:bot(1), ctx:bot(2), ctx:bot(3)
    for i = 0, ctx:bot_count() - 1 do
        if route.travel(ctx, ctx:bot(i), ALTAR_ENTRANCE) == false then
            return ctx:fail("자쿰의 제단 입구로 이동 실패")
        end
    end

    if ask(ctx, member, ADOBIS, "원정대장이 되시겠습니까", 0, "원정대장이 되셨습니다") == false then
        return false
    end
    if ask(ctx, leader, ADOBIS, "무엇을 하시겠습니까", 1, "원정대에 가입했습니다") == false then
        return false
    end
    if bounce(ctx, member) == false then
        return false
    end
    if ask(ctx, leader, ADOBIS, "원정대장이 되시겠습니까", 0, "원정대장이 되셨습니다") == false then
        return ctx:fail("원정대장이 채널을 옮겨도 원정대가 해산되지 않음")
    end

    if ask(ctx, member, ADOBIS, "무엇을 하시겠습니까", 1, "원정대에 가입했습니다") == false then
        return false
    end
    if ask(ctx, late, ADOBIS, "무엇을 하시겠습니까", 1, "원정대에 가입했습니다") == false then
        return false
    end
    if bounce(ctx, late) == false then
        return false
    end
    local list = ask(ctx, leader, ADOBIS, "원정대장님 무엇을", 0, "원정대원 리스트")
    if list == false then
        return false
    end
    if list.text:find(late:name(), 1, true) ~= nil then
        return ctx:fail("채널을 옮긴 원정대원이 명단에 남음: " .. list.text)
    end
    if ask(ctx, late, ADOBIS, "무엇을 하시겠습니까", 1, "원정대에 가입했습니다") == false then
        return false
    end

    -- A banned member who left the channel and came back can still be allowed in.
    if open(ctx, leader, ADOBIS, "원정대장님 무엇을") == false then
        return false
    end
    if pick(ctx, leader, 1, "추방할 원정대원", 1) == false then
        return false
    end
    if bounce(ctx, late) == false then
        return false
    end
    if open(ctx, leader, ADOBIS, "원정대장님 무엇을") == false then
        return false
    end
    if pick(ctx, leader, 2, "허가할 제재 유저", 0) == false then
        return false
    end

    if open(ctx, leader, ADOBIS, "원정대장님 무엇을") == false then
        return false
    end
    local warp = leader:request(resp.warp, req.dialog { dialog_type = DIALOG_LIST, next = true, selected = 3 },
        function(p)
            return p.character.map == ZAKUM_ALTAR
        end)
    if warp == false then
        return ctx:fail("원정대 입장 선언 뒤 제단으로 이동하지 않음")
    end
    if pq.wait_map(ctx, member, ZAKUM_ALTAR) == false or pq.wait_map(ctx, late, ZAKUM_ALTAR) == false then
        return false
    end
    if ask(ctx, waiter, ADOBIS, "대기자 명단을 변경하시겠습니까", 0, "대기자 명단에 등록되었습니다") == false then
        return false
    end
    return leader
end

local function promote(ctx, leader)
    local member, late, waiter = ctx:bot(0), ctx:bot(2), ctx:bot(3)
    if member:map_move(ZAKUM_DOOR) == false or late:map_move(ZAKUM_DOOR) == false then
        return ctx:fail("제단에서 나가기 실패")
    end
    local notice = leader:request_on(waiter, resp.notice, req.normal_chat { message = "/맵이동 " .. ZAKUM_DOOR },
        function(p)
            return p.message:find(waiter:name() .. "님이 자쿰 원정대장이 되었습니다", 1, true) ~= nil
        end, 15000)
    if notice == false then
        return ctx:fail("전투가 끝나도 대기자가 원정대장이 되지 않음")
    end
    if pq.wait_map(ctx, leader, ZAKUM_DOOR) == false or route.travel(ctx, leader, ALTAR_ENTRANCE) == false then
        return false
    end
    if open(ctx, waiter, ADOBIS, "원정대장님 무엇을") == false then
        return false
    end
    waiter:dialog(false)

    if ask(ctx, leader, ADOBIS, "무엇을 하시겠습니까", 1, "원정대에 입장한 기록이 있습니다") == false then
        return ctx:fail("입장 기록이 있는데 원정대에 참가됨")
    end
    if pq.command(leader, "/원정대제한초기화 zakum", "자쿰 원정대 입장 제한 초기화") == false then
        return ctx:fail("원정대 입장 제한 초기화 실패")
    end
    if ask(ctx, leader, ADOBIS, "무엇을 하시겠습니까", 1, "원정대에 가입했습니다") == false then
        return false
    end
    if late:map_move(ZAKUM_DOOR) == false or pq.move(late, -722, -217) == false then
        return ctx:fail("자쿰으로 통하는 문 앞으로 이동 실패")
    end
    if pq.portal(ctx, late, "ps00", ALTAR_ENTRANCE) == false then
        return ctx:fail("전투가 끝났는데 Zakum05 포탈이 막혀 있음")
    end
    return bounce(ctx, waiter)
end

local function zakum(ctx)
    local bot = recruit(ctx)
    if bot == false then
        return false
    end
    if pq.command(bot, "/아이템생성 " .. EYE_OF_FIRE .. " 1", "아이템 생성") == false then
        return ctx:fail("불의 눈 생성 실패")
    end
    if pq.move(bot, -10, -225) == false then
        return ctx:fail("제단 위로 이동 실패")
    end
    if bot:drop(EYE_OF_FIRE, 1) == nil then
        return ctx:fail("불의 눈 버리기 실패")
    end
    local body = bot:request(resp.spawn_mob, nil, function(p)
        return p.mob.mob_id == ZAKUM_BODY
    end, 15000)
    if body == false then
        return ctx:fail("제단에 불의 눈을 놓아도 자쿰이 나타나지 않음")
    end
    local waiter = ctx:bot(3)
    if waiter:map_move(ZAKUM_DOOR) == false or pq.move(waiter, -722, -217) == false then
        return ctx:fail("자쿰으로 통하는 문 앞으로 이동 실패")
    end
    local blocked = waiter:request(resp.notice, req.warp { target = 4294967295, portal_name = "ps00" }, function(p)
        return p.message:find("이미 자쿰과의 전투가 시작되어", 1, true) ~= nil
    end)
    if blocked == false then
        return ctx:fail("자쿰이 소환됐는데 Zakum05 포탈이 막히지 않음")
    end
    if waiter:force_move(ALTAR_ENTRANCE, "전투 중 막힌 Zakum05를 확인한 대기자는 원래 서 있던 제단 입구로 돌아감") == false then
        return ctx:fail("제단 입구로 돌아가기 실패")
    end
    if slay(ctx, bot, ZAKUM_FINAL) == false then
        return false
    end
    return promote(ctx, bot)
end

local function horntail_head(ctx, bot, x, y, head, next_map)
    if pq.move(bot, x, y) == false then
        return ctx:fail("혼테일 머리 위치로 이동 실패")
    end
    if bot:request(resp.spawn_mob, req.warp { target = 4294967295, portal_name = "mob00" }, nil, 10000) == false then
        return ctx:fail("혼테일 머리가 나타나지 않음 (맵 " .. bot:map() .. ")")
    end
    if slay(ctx, bot, head) == false then
        return false
    end
    return pq.portal(ctx, bot, "next00", next_map)
end

local function horntail(ctx)
    local bot = expedite(ctx, EXPEDITION_MARK, HORNTAIL_ENTRANCE, HORNTAIL_CAVE1)
    if bot == false then
        return false
    end
    if horntail_head(ctx, bot, 970, 225, HORNTAIL_LEFT_HEAD, HORNTAIL_CAVE2) == false then
        return false
    end
    if horntail_head(ctx, bot, -439, 251, HORNTAIL_RIGHT_HEAD, HORNTAIL_CAVE3) == false then
        return false
    end
    local seal = pq.seek_reactor(ctx, bot, pq.reactor_by_id(HORNTAIL_SEAL))
    if seal == false then
        return false
    end
    if pq.break_reactor(ctx, bot, seal) == false then
        return false
    end
    if pq.move(bot, 71, 260) == false then
        return ctx:fail("혼테일 앞으로 이동 실패")
    end
    -- The one the Horntail kill buff reached shows the nine spirits.
    local nine_spirits = false
    ctx:hook("nine_spirits", function(_, b, p, name)
        if b:id() == bot:id() and name == resp.show_self_skill_effect and p.type == NINE_SPIRIT_EFFECT
            and p.skill_id == HORNTAIL_BUFF then
            nine_spirits = true
        end
    end)
    if slay(ctx, bot, HORNTAIL_FINAL) == false then
        return false
    end
    ctx:sleep(1000)
    if not nine_spirits then
        return ctx:fail("혼테일 처치 뒤 아홉 정령 이펙트가 오지 않음")
    end
    return true
end

local function pinkbean(ctx)
    local bot = expedite(ctx, TEMPLE_KEEPER, PINKBEAN_ENTRANCE, PINKBEAN_TWILIGHT)
    if bot == false then
        return false
    end
    -- The leader is on Beyond the Ruins, which waking Pink Bean ends. The way to the temple resets quests, so this
    -- comes after.
    if pq.command(bot, "/봇초기화 140 0 0 - " .. BEYOND_THE_RUINS .. ":1", "봇초기화 완료") == false then
        return ctx:fail("원정대장 퀘스트 설정 실패")
    end
    local awakened, completed = nil, false
    ctx:hook("beyond_the_ruins", function(_, b, p, name)
        if b:id() ~= bot:id() then
            return
        end
        if name == resp.update_quest and p.quest_status.quest_id == AWAKENED then
            awakened = p.quest_status.status_record
        elseif name == resp.show_quest_completion and p.quest_id == BEYOND_THE_RUINS then
            completed = true
        end
    end)
    if pq.move(bot, -190, -42) == false then
        return ctx:fail("키르스턴 앞으로 이동 실패")
    end
    local oid = bot:npc(KIRSTON)
    if oid == nil then
        return ctx:fail("신들의 황혼에 들어가도 키르스턴이 없음")
    end
    local dlg = bot:npc_click(oid)
    if dlg == false then
        return ctx:fail("키르스턴 대화가 오지 않음")
    end
    local summon = bot:request(resp.spawn_mob, req.dialog { dialog_type = dlg.enable_escape and 11 or 12, next = true },
        nil, 15000)
    ctx:sleep(500)
    ctx:unhook("beyond_the_ruins")
    if summon == false then
        return ctx:fail("키르스턴의 거울을 깨도 핑크빈이 소환되지 않음")
    end
    if awakened ~= "1" or completed == false then
        return ctx:fail("핑크빈이 깨어나도 폐허 너머에가 끝나지 않음: " .. tostring(awakened) .. " " .. tostring(completed))
    end
    return slay(ctx, bot, PINKBEAN_FINAL)
end

test_suite {
    name = "Boss: 원정대 보스",
    bot_count = 10,

    on_initialize = function(ctx)
        for i = 0, ctx:bot_count() - 1 do
            local bot = ctx:bot(i)
            if pq.command(bot, "/레벨바꾸기 140", "레벨 설정") == false then
                return ctx:fail("레벨 설정 실패")
            end
            if pq.command(bot, "/원정대제한초기화", "입장 제한 초기화") == false then
                return ctx:fail("원정대 입장 제한 초기화 실패")
            end
            if pq.command(bot, "/플레이어모드", "플레이어 모드: enabled") == false then
                return ctx:fail("플레이어 모드 설정 실패")
            end
            if pq.command(bot, "/무적", "무적 상태: enabled") == false then
                return ctx:fail("무적 설정 실패")
            end
        end
        return true
    end,

    scenarios = {
        {
            parallel = {
                function(ctx)
                    return zakum(crew(ctx, 0, 4))
                end,
                function(ctx)
                    return horntail(crew(ctx, 4, 3))
                end,
                function(ctx)
                    return pinkbean(crew(ctx, 7, 3))
                end,
            },
        },
    },
}
