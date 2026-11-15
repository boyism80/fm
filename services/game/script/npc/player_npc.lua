local COOLDOWN_RECORD = "player_npc.refresh"
local COOLDOWN_SEC = 86400

return {
    on_click = function(me, npc)
        if not npc:owned_by(me) then
            me:dialog(npc, string.format("안녕하세요? 저는 레벨 200을 달성한 %s입니다.", npc:player_name()))
            return
        end
        if not me:dialog(npc, "자신의 아바타를 업데이트 하시겠습니까?", DIALOG.YesNo) then
            return
        end
        if me:records():get(COOLDOWN_RECORD) > 0 then
            me:dialog(npc, "아바타는 24시간에 한 번만 업데이트할 수 있습니다.")
            return
        end
        if not refresh_player_npc(me, npc) then
            me:dialog(npc, "아바타 업데이트에 실패했습니다.")
            return
        end
        me:records():set(COOLDOWN_RECORD, 1, { every = COOLDOWN_SEC })
        me:dialog(npc, "아바타가 업데이트되었습니다.")
    end,
}
