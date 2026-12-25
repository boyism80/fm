local pq = require("script/lib/party_quest")

return {
    on_enter = function(me)
        local map = me:map()
        if map == nil then
            return
        end
        local door = map:find_reactor_name("jnr3_out2")
        if door ~= nil and door:state() > 0 then
            me:play_portal_sound()
            pq.warp(me, 926110202)
        else
            me:portal_closed()
        end
    end
}
