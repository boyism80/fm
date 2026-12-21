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

-- Drink the attack potion the ground is hunted with (g.boost) once its buff is off, while the bot carries one.
local function boosted(s)
    local b = hunt.ground.boost
    if b == nil or (s.buffs[b.id] or 0) > 0 or bag.count(s, b.id) == 0 then
        return
    end
    local act = { kind = "use", item = b.id }
    if not blocked(act) then
        return act, "boost"
    end
end

local field = { name = "field", reflexes = { mend, boosted, skills.keep_up(skills.SUMMONS, "summon") } }

field.act = function(s)
    local g = hunt.ground
    if s.events.empty then
        log("ground " .. g.map .. " empty")
    end
    memory.start_trip(s)
    return {
        kind = "hunt",
        map = g.map,
        mp_time = g.mp_time,
        hp_time = g.hp_time,
        hp_gain = g.hp_gain,
        mp_gain = g.mp_gain,
        meso_time = memory.meso_time,
        hp_use = g.hp_use,
        death_time = g.death_time,
        boost = g.boost and g.boost.attack or 0,
        ["until"] = bag.limits(s),
    }, "hunt"
end

return field
