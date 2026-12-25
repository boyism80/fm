local grounds = require("lib.grounds")
local memory = require("lib.memory")

local hunt = {
    name = "hunt",
    ground = nil,
}

hunt.when = function(s)
    return hunt.ground ~= nil
end

function hunt.observe(s)
    local g = hunt.ground
    if g == nil then
        return
    end
    if s.party ~= nil and not s.party.leader then
        if g.map ~= s.party.ground then
            hunt.ground = nil
        end
    elseif s.events.levelup then
        log("level " .. s.level .. ": choose the ground again")
        hunt.ground = nil
    elseif blocked({ kind = "hunt", map = g.map }) or memory.trip_seconds(g.map) ~= g.trip or grounds.outdone(s, g) then
        hunt.ground = nil
    end
end

return hunt
