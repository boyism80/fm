-- Hunting is what the bot does once it has a ground: the errands of the town it comes through, the way back to town
-- when it runs short, the way to the ground, and the hunt there. Its children are put together in brain.lua.

local memory = require("lib.memory")

local hunt = {
    name = "hunt",
    ground = nil, -- the hunting ground it chose
}

hunt.when = function(s)
    return hunt.ground ~= nil
end

-- The ground stands until the hunt there fails or shows it too hard. A new level changes which grounds suit the
-- character, so the leader or a solo bot looks again; mates hunt where the leader leads.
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
    elseif blocked({ kind = "hunt", map = g.map }) or memory.hardness(s, g.map) > g.hard then
        hunt.ground = nil
    end
end

return hunt
