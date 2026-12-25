-- NPC name (String.wz/Npc.img.xml): 압둘라 8세

local coliseum = require("script/lib/ariant_coliseum")

return {
    on_click = function(me, npc)
        local points = coliseum.points(me)
        if points < coliseum.CHAIR_POINTS then
            me:dialog(npc,
                string.format("귀찮아~ 보석은 왕비에게 주라고~ 투기대회 점수를 #b%d점#k 모아 오면 #b#t%d##k를 주지. 지금은 #b%d점#k이군.",
                    coliseum.CHAIR_POINTS, coliseum.CHAIR, points), false, false)
            return
        end
        if not me:dialog_yes_no(npc, string.format("오호, #b%d점#k이나 모았군! #b%d점#k을 내고 #b#t%d##k를 받겠나?", points, coliseum.CHAIR_POINTS, coliseum.CHAIR)) then
            return
        end
        if not coliseum.buy_chair(me) then
            me:dialog(npc, "설치 창에 빈칸이 없잖아~ 비우고 다시 오라고~", false, false)
        end
    end
}
