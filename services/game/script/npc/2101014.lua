-- NPC name (String.wz/Npc.img.xml): 세자르

local coliseum = require("script/lib/ariant_coliseum")

local RULES =
"규칙은 간단하네. 2명에서 6명이 8분 동안 겨루고, #b#t4031868##k을 가장 많이 가진 용사가 이기네.\r\n\r\n전갈의 체력을 40% 아래로 줄인 다음 #b#t2270002##k을 쓰면 보석을 얻을 수 있지. 돌이 언제나 통하는 것은 아니니 여러 번 써 보게."

local function status(room_id, room)
    local sm = state_machine(coliseum.GROUP):get(tostring(room_id))
    if sm == nil or sm:disposed() then
        return room.name .. " (비어 있음)"
    end
    if coliseum.started(sm) then
        return room.name .. " (겨루는 중)"
    end
    return string.format("%s (%d/%d명 대기)", room.name, #sm:players(), coliseum.MAX_PLAYERS)
end

local function enter(me, room_id)
    local group = state_machine(coliseum.GROUP)
    local sm = group:get(tostring(room_id))
    if sm == nil or sm:disposed() then
        sm = group:create(tostring(room_id), me)
        if sm == nil then
            return false
        end
        sm:enter_player(me)
        sm:start()
        return true
    end
    if coliseum.started(sm) or #sm:players() >= coliseum.MAX_PLAYERS then
        return false
    end
    sm:enter_player(me)
    return true
end

return {
    on_click = function(me, npc)
        local choices = {}
        for i, room in ipairs(coliseum.ROOMS) do
            choices[i] = status(i, room)
        end
        choices[#choices + 1] = "투기대회의 규칙을 알려 주세요."
        local sel = me:dialog_list(npc, "투기대회를 시작하고 싶은가? 들어갈 투기장을 고르게나. 가장 먼저 들어간 용사가 시합을 시작할 수 있네.", choices)
        if sel == nil then
            return
        end
        if sel == #choices then
            me:dialog(npc, RULES, false, false)
            return
        end
        local refused = coliseum.refusal(me)
        if refused ~= nil then
            me:dialog(npc, refused, false, false)
            return
        end
        if not enter(me, sel) then
            me:dialog(npc, "그 투기장은 이미 시작했거나 자리가 없네. 다른 투기장을 골라 보게.", false, false)
        end
    end
}
