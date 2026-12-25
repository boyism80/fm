-- Item name (String.wz/Cash.img.xml): 1차 스킬 SP 되돌리기 주문서

return {
    on_cash = function(me, item_id, text, ear, pet_sn, input)
        return me:reset_sp(input.to, input.from, item_id - 5050000)
    end,
}
