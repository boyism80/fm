-- NPC name (String.wz/Npc.img.xml): 세자르

local coliseum = require("script/lib/ariant_coliseum")
local pq = require("script/lib/party_quest")

local function member_names(players)
    local names = {}
    for i, player in ipairs(players) do
        names[i] = string.format("#b%s#k (레벨 %d)", player:name(), player:level())
    end
    return table.concat(names, "\r\n")
end

local function wait_for_start(me, npc, sm)
    local players = sm:players()
    local text = "이 투기장에 모인 용사들이네.\r\n\r\n" .. member_names(players)
    if players[1]:id() ~= me:id() then
        if me:dialog_list(npc, text, { "투기장에서 나가겠습니다." }) == 1 then
            me:map(coliseum.HALL_MAP, 0)
        end
        return
    end
    local sel = me:dialog_list(npc, text, { "시합을 시작하겠습니다.", "투기장에서 나가겠습니다." })
    if sel == nil then
        return
    end
    if sel == 2 then
        me:map(coliseum.HALL_MAP, 0)
        return
    end
    if #sm:players() < coliseum.MIN_PLAYERS and not pq.is_gm(me) then
        me:dialog(npc, "혼자서는 겨룰 수 없네. 상대가 들어올 때까지 기다리게.", false, false)
        return
    end
    sm:call_hook("on_open", me)
end

local function supply(me, npc)
    local sel = me:dialog_list(npc, "내게 말해서 속성의 돌을 받아가게.", {
        "#t2270002#을 받겠습니다.",
        "시합을 포기하겠습니다.",
    })
    if sel == 1 then
        if not coliseum.give_stones(me) then
            me:dialog(npc, "아직 돌이 남아 있거나 소비 창에 빈칸이 없군. 돌을 다 쓰면 다시 오게.", false, false)
        end
        return
    end
    if sel ~= 2 then
        return
    end
    if me:dialog_yes_no(npc, "지금 나가면 보상을 받을 수 없네. 정말 포기하겠나?") then
        me:map(coliseum.EXIT_MAP, 0)
    end
end

return {
    on_click = function(me, npc)
        local sm = me:state_machine()
        if sm == nil then
            me:dialog(npc, "투기대회는 대기실에서 신청하게나.", false, false)
            return
        end
        if not coliseum.started(sm) then
            wait_for_start(me, npc, sm)
            return
        end
        if sm:get_property("phase") == coliseum.PHASE.BATTLE then
            supply(me, npc)
            return
        end
        me:dialog(npc, "시합은 끝났네. 보석을 왕비님께 가져가게.", false, false)
    end
}
