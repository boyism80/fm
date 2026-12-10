-- Hunting is what the bot does once it has a ground: the errands of the town it comes through, the way back to town
-- when it runs short, the way to the ground, and the hunt there. Its children are put together in brain.lua.

local grounds = require("lib.grounds")
local memory = require("lib.memory")

local hunt = {
    name = "hunt",
    ground = nil, -- the hunting ground it chose
}

hunt.when = function(s)
    return hunt.ground ~= nil
end

-- The ground stands until the hunt there fails, shows it too hard, ends a trip out there, which tells how long its
-- potions last there and leaves it the meso that prices them, or has gone on long enough to tell what the ground yields
-- (grounds.unweighed), or the bot's wealth is down to the floor at which it leaves a ground that loses it meso (g.floor)
-- or up to what it went for meso for (memory.goal). A new level changes which grounds suit the character, so the leader
-- or a solo bot looks again; mates hunt where the leader leads.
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
    elseif blocked({ kind = "hunt", map = g.map }) or memory.hardness(s, g.map) > g.hard
        or memory.trip_seconds(g.map) ~= g.trip or grounds.unweighed(g)
        or (g.floor ~= nil and s.wealth <= g.floor) or (memory.goal ~= nil and s.wealth >= memory.goal) then
        hunt.ground = nil
    end
end

return hunt
