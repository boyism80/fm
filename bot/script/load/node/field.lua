-- The hunt on the ground: Go's hunt executor swings at the mobs of the bot's zone until a limit is crossed.

local bag = require("lib.bag")
local memory = require("lib.memory")
local skills = require("lib.skills")
local hunt = require("node.hunt")

local field = { name = "field" }

field.act = function(s)
    local g = hunt.ground
    if s.events.empty then
        log("ground " .. g.map .. " empty")
    end
    memory.start_trip(s)
    local lo, hi = zone(g.map, s.party_index, s.party_size)
    local limits = { hp = 0.5, free_slots = 2 }
    if bag.potion_count(s, "mp") > 0 then
        limits.mp = 0.3
    end
    if bag.needs_projectiles(s) then
        limits.projectiles = 50
    end
    return {
        kind = "hunt",
        map = g.map,
        skills = skills.attacks(s, g),
        zone = { lo, hi },
        ["until"] = limits,
    }, "hunt"
end

return field
