-- NPC name (String.wz/Npc.img.xml): 아레다

local coliseum = require("script/lib/ariant_coliseum")

return {
    on_click = function(me, npc)
        local count = coliseum.jewels(me)
        if count < coliseum.MIN_JEWELS then
            me:dialog(npc, string.format("보석을.. 보석을 어서 줘!! 적어도 #b%d개#k는 가져와야 상을 내리지.", coliseum.MIN_JEWELS), false, false)
            return
        end
        if not me:dialog_yes_no(npc, string.format("어머, #b#t4031868# %d개#k를 가져왔구나! 모두 내게 바치겠니?", count)) then
            return
        end
        local points = coliseum.sell_jewels(me)
        if points == nil then
            return
        end
        me:dialog(npc,
            string.format("아름다워라! 상으로 투기대회 점수 #b%d점#k을 주마. 지금까지 모은 점수는 #b%d점#k이란다.", points, coliseum.points(me)), false,
            false)
    end
}
