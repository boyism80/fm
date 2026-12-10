-- The hunt on the ground: Go's hunt executor swings at the mobs of the bot's zone until a limit is crossed.

local bag = require("lib.bag")
local memory = require("lib.memory")
local skills = require("lib.skills")
local hunt = require("node.hunt")

-- Heal the party when the HP it gives back to the bot and the mates in its area, at the ground's price of HP, is worth
-- more than the cast: its MP at the price of MP and the seconds of hunting its action takes.
local function mend(s)
    if s.party == nil or s.skills[skills.HEAL] == nil then
        return
    end
    local sk = skill(skills.HEAL)
    local cast = { kind = "cast", skill = skills.HEAL }
    if sk == nil or sk.mends == nil or sk.refusal ~= "" or blocked(cast) then
        return
    end
    local g = hunt.ground
    if sk.mends * g.hp_time > sk.seconds + sk.mp * g.mp_time then
        return cast, "mend"
    end
end

local field = { name = "field", reflexes = { mend, skills.keep_up(skills.SUMMONS, "summon") } }

field.act = function(s)
    local g = hunt.ground
    if s.events.empty then
        log("ground " .. g.map .. " empty")
    end
    memory.start_trip(s)
    local limits = { hp = bag.band(s, "hp").low, free_slots = 2 }
    if bag.drinks(s, "mp") > 0 then
        limits.mp = bag.band(s, "mp").low
    end
    if bag.needs_projectiles(s) then
        limits.projectiles = 50
    end
    return {
        kind = "hunt",
        map = g.map,
        mp_time = g.mp_time,
        hp_time = g.hp_time,
        ["until"] = limits,
    }, "hunt"
end

return field
