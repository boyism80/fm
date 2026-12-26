-- NPC name (String.wz/Npc.img.xml): 가가

local default = require("script/npc/default")

-- What the client sends for "춤춰봐" and "노래해".
local ACTIONS = {
    act1 = true,
    act2 = true,
}

return {
    on_click = default.on_click,

    on_say = function(me, npc, action)
        if ACTIONS[action] then
            npc:show_effect(action, me)
        end
    end
}
