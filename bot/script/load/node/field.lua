local bag = require("lib.bag")
local memory = require("lib.memory")
local skills = require("lib.skills")
local hunt = require("node.hunt")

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
        blow_time = g.blow_time,
        death_time = g.death_time,
        boost = g.boost and g.boost.attack or 0,
        ["until"] = bag.limits(s),
    }, "hunt"
end

return field
