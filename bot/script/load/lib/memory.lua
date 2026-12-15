-- What the bot remembers across its activities: how much it carries out, what its
-- trips out use, and what a meso is worth to it.

local bag = require("lib.bag")

-- The projectiles the bot takes out before a trip out has told it how many it fires.
local FIRST_SHOTS = 800

local memory = {
    out_since = nil, -- when the bot last started hunting on what it bought in town
    out_used = nil,  -- what the potions it drank since filled of HP and MP, and the projectiles it fired
    out_items = nil, -- the potions it carried and the projectiles it had at its last decision out there
    out_map = nil,   -- the ground it last hunted on this trip out
    trips = {},      -- map -> the seconds, the count, and the HP, MP and projectiles used of trips out that ended there
    goal = nil,      -- what it hunts a ground that pays for itself until it has (grounds.saved)
    meso_time = 0,   -- the seconds of hunting a meso is worth to it (lib.grounds)
}

-- The potions the bot carries for HP or MP, by item, and the projectiles it has.
local function carried(s)
    local items = { projectiles = s.projectiles }
    for _, stat in ipairs({ "hp", "mp" }) do
        for _, p in ipairs(bag.potions(s, stat)) do
            items[p.id] = p.n
        end
    end
    return items
end

-- A trip out starts when the bot first hunts on what it bought in town.
function memory.start_trip(s)
    if memory.out_since == nil then
        memory.out_since = s.now
        memory.out_used = { hp = 0, mp = 0, projectiles = 0 }
        memory.out_items = carried(s)
    end
    memory.out_map = s.map
end

-- What the bot used since its last decision out there: the potions it has fewer of, at what a drink of each fills
-- (bag.gain), and the projectiles. What it picks up meanwhile is none of it: counted against what it used, the potions
-- its pet picked up made a Night Lord's trips use no MP, so it sold its MP potions as more than it needed and went
-- back to town for them again and again (docs/bot-history.ko.md 2026-12-16).
local function tally(s)
    local items = carried(s)
    for id, n in pairs(memory.out_items) do
        local fewer = n - (items[id] or 0)
        if fewer > 0 then
            if id == "projectiles" then
                memory.out_used.projectiles = memory.out_used.projectiles + fewer
            else
                for _, stat in ipairs({ "hp", "mp" }) do
                    memory.out_used[stat] = memory.out_used[stat] + fewer * bag.gain(s, item(id), stat)
                end
            end
        end
    end
    memory.out_items = items
end

-- A trip out ends, by coming back to town or by dying: the potions it drank count toward what it uses up there.
function memory.end_trip(s)
    if memory.out_since ~= nil then
        local trip = memory.trips[memory.out_map] or { seconds = 0, count = 0, hp = 0, mp = 0, projectiles = 0 }
        trip.seconds = trip.seconds + s.now - memory.out_since
        trip.count = trip.count + 1
        for _, key in ipairs({ "hp", "mp", "projectiles" }) do
            trip[key] = trip[key] + memory.out_used[key]
        end
        memory.trips[memory.out_map] = trip
    end
    memory.out_since, memory.out_used, memory.out_items = nil, nil, nil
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
    if memory.out_since ~= nil and town_of(s.map) == nil then
        tally(s)
    end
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
