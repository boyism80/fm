-- NPC name (String.wz/Npc.img.xml): 가위바위보 운영자

local rock_paper_scissors = require("script/lib/rock_paper_scissors")

return {
    on_click = function(me, npc)
        local sel = me:dialog_list(npc, "가위바위보로는 저를 이길 자가 없답니다. 저에게 도전하시겠어요?\r\n", {
            "도전하겠습니다.",
            "규칙을 알려 주세요.",
        })
        if sel == nil then
            return
        end
        if sel == 2 then
            me:dialog(npc,
                string.format(
                    "한 번 도전하는 데 #b%d 메소#k입니다. 이기면 그만두고 증명서를 받거나, 계속해서 더 높은 연승에 도전할 수 있습니다. 비기면 다시 고르면 됩니다.\r\n\r\n#r지거나 제한 시간 안에 고르지 못하면 그때까지의 연승은 사라집니다.#k 연승은 최대 10번까지입니다. 증명서는 #b폴, 쟝, 마틴, 토니#k에게 가져가 주세요.",
                    rock_paper_scissors.FEE))
            return
        end
        local opened = me:open_rock_paper_scissors(npc, {
            fee = rock_paper_scissors.FEE,
            certificates = rock_paper_scissors.CERTIFICATES,
        })
        if not opened then
            me:dialog(npc, "다른 창을 닫고 다시 말을 걸어 주세요.")
        end
    end,
}
