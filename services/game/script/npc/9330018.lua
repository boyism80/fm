-- NPC name (String.wz/Npc.img.xml): 노점상 주인 오씨

local operator_shop = require("script/lib/operator_shop")

return {
    on_click = function(me, npc)
        if not operator_shop.opened_at(me:map()) then
            local lines = npc:dialogues()
            me:dialog(npc, lines[math.random(#lines)])
            return
        end
        if not me:open_admin_shop(npc, operator_shop.GOODS) then
            me:dialog(npc, "다른 창을 닫고 다시 말을 걸어 주게.")
        end
    end,
}
