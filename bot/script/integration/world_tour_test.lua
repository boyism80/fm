local pq = require("script/integration/lib/party_quest")

local HENESYS = 100000000
local MUSHROOM_SHRINE = 800000000
local PERION = 102000000
local SPINEL = 9000020
local SPINEL_JAPAN = 2
local DIALOG_YES_NO = 1
local DIALOG_LIST = 4

local function travel(ctx, bot, npc, selected, map_id)
    local oid = pq.npc(ctx, bot, npc)
    if oid == false then
        return false
    end
    local dlg = bot:npc_click(oid)
    if dlg == false or dlg.selections == nil then
        return ctx:fail("선택지가 오지 않음: " .. npc)
    end
    if bot:request(resp.dialog_yes_no, req.dialog { dialog_type = DIALOG_LIST, next = true, selected = selected }, nil,
            5000) == false then
        return ctx:fail("이동 확인이 오지 않음: " .. npc)
    end
    local warp = bot:request(resp.warp, req.dialog { dialog_type = DIALOG_YES_NO, next = true }, function(p)
        return p.character.map == map_id
    end, 10000)
    if warp == false then
        return ctx:fail("맵 이동 실패: " .. map_id)
    end
    return dlg
end

local function returns_to_departure(ctx)
    local bot = ctx:bot(0)
    if pq.command(bot, "/봇초기화 30 0 10000 -", "봇초기화 완료") == false then
        return ctx:fail("봇 초기화 실패")
    end
    if bot:instance_move(PERION) == false then
        return ctx:fail("페리온 이동 실패")
    end
    if travel(ctx, bot, SPINEL, SPINEL_JAPAN, MUSHROOM_SHRINE) == false then
        return false
    end
    local back = travel(ctx, bot, SPINEL, 0, PERION)
    if back == false then
        return false
    end
    if back.selections[1]:find("#m" .. PERION .. "#", 1, true) == nil then
        return ctx:fail("스피넬 귀환지가 출발 마을이 아님: " .. back.selections[1])
    end
    return true
end

local function no_departure_returns_henesys(ctx)
    local bot = ctx:bot(0)
    if pq.command(bot, "/봇초기화 30 0 10000 -", "봇초기화 완료") == false then
        return ctx:fail("봇 초기화 실패")
    end
    if bot:instance_move(MUSHROOM_SHRINE) == false then
        return ctx:fail("버섯신사 이동 실패")
    end
    local back = travel(ctx, bot, SPINEL, 0, HENESYS)
    if back == false then
        return false
    end
    if back.selections[1]:find("#m" .. HENESYS .. "#", 1, true) == nil then
        return ctx:fail("저장 위치 없는 귀환지가 헤네시스가 아님: " .. back.selections[1])
    end
    return true
end

test_suite {
    name = "World tour: 스피넬 귀환·저장 위치 없는 귀환",
    bot_count = 1,

    scenarios = {
        no_departure_returns_henesys,
        returns_to_departure,
    },
}
