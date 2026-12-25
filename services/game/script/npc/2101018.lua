-- NPC name (String.wz/Npc.img.xml): 세자르

local coliseum = require("script/lib/ariant_coliseum")

return {
    on_click = function(me, npc)
        local refused = coliseum.refusal(me)
        if refused ~= nil then
            me:dialog(npc, refused, false, false)
            return
        end
        if not me:dialog_yes_no(npc, "아리안트 투기대회! 정확한 판단력과 빠른 순발력, 그리고 강력한 힘까지 고루 시험하는 이 전사들의 축제에 참여해 보는 것은 어떤가. #b투기장 대기실#k로 안내해 주겠네.") then
            return
        end
        coliseum.visit(me)
    end
}
