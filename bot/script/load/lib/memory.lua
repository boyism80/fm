-- What the bot remembers across its activities: how much it carries out, what its
-- trips out use, and what a meso is worth to it.

local bag = require("lib.bag")

-- The projectiles the bot takes out before a trip out has told it how many it fires.
local FIRST_SHOTS = 800

local memory = {
    out_since = nil, -- when the bot last started hunting on what it bought in town
    out_held = nil,  -- what its potions filled of HP and MP then (bag.held), and the projectiles it carried
    out_map = nil,   -- the ground it last hunted on this trip out
    trips = {},      -- map -> the seconds, the count, and the HP, MP and projectiles used of trips out that ended there
    goal = nil,      -- what it hunts a ground that pays for itself until it has (grounds.saved)
    meso_time = 0,   -- the seconds of hunting a meso is worth to it (lib.grounds)
}

-- A trip out starts when the bot first hunts on what it bought in town.
function memory.start_trip(s)
    if memory.out_since == nil then
        memory.out_since = s.now
        memory.out_held = { hp = bag.held(s, "hp"), mp = bag.held(s, "mp"), projectiles = s.projectiles }
    end
    memory.out_map = s.map
end

-- A trip out ends, by coming back to town or by dying: the potions it drank count toward what it uses up there.
function memory.end_trip(s)
    if memory.out_since ~= nil then
        local trip = memory.trips[memory.out_map] or { seconds = 0, count = 0, hp = 0, mp = 0, projectiles = 0 }
        trip.seconds = trip.seconds + s.now - memory.out_since
        trip.count = trip.count + 1
        for _, stat in ipairs({ "hp", "mp" }) do
            trip[stat] = trip[stat] + math.max(memory.out_held[stat] - bag.held(s, stat), 0)
        end
        trip.projectiles = trip.projectiles + math.max(memory.out_held.projectiles - s.projectiles, 0)
        memory.trips[memory.out_map] = trip
    end
    memory.out_since, memory.out_held = nil, nil
    memory.out_map = nil
end

-- How much HP or MP (stat) the potions filled a second of the trips out that ended on ground `map`, or how many
-- projectiles it fired a second there, or nil before one did.
function memory.use_rate(map, stat)
    local trip = memory.trips[map]
    if trip == nil or trip.seconds <= 0 then
        return nil
    end
    return trip[stat] / trip.seconds
end

-- How many projectiles the bot takes out to ground `map` for `seconds` of hunting, as it takes potions: what its trips
-- out there fired a second, a set's worth at least. A Night Lord that took a set of 800 stars out went back to town for
-- more every four and a half minutes, 7% of its hunt (docs/bot-history.ko.md 2026-12-15).
function memory.shots(map, seconds)
    local rate = memory.use_rate(map, "projectiles") or 0
    return math.max(math.ceil(rate * seconds), FIRST_SHOTS)
end

-- How long a trip out lasted on ground `map` on average, or nil before one ended there: what its potions and its bag
-- hold out against that ground.
function memory.trip_seconds(map)
    local trip = memory.trips[map]
    if trip == nil then
        return nil
    end
    return trip.seconds / trip.count
end

-- A death and coming back to town end a trip out. What a death costs lowers what its ground yields (Go's ledger).
function memory.observe(s)
    if s.events.dead then
        log(string.format("died on %d after %ds with %.1f drinks", s.map,
            memory.out_since ~= nil and s.now - memory.out_since or 0, bag.drinks(s, "hp")))
        memory.end_trip(s)
    end
    if town_of(s.map) ~= nil then
        memory.end_trip(s)
    end
end

return memory
