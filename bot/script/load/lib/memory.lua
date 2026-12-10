-- What the bot remembers across its activities: the maps that showed it too hard, how much it carries out, what its
-- trips out use, and what the ground it chose spends and earns.

local bag = require("lib.bag")

local SHORT_TRIP = 300 -- seconds; potions that run out sooner than this mean the ground burns them too fast

local memory = {
    deaths = {},                       -- map -> deaths there that showed it too hard, when solo
    supply = { projectiles = 800 },    -- projectiles it carries out
    out_since = nil,                   -- when the bot last started hunting on what it bought in town
    out_held = nil,                    -- what its potions filled of HP and MP then (bag.held)
    out_map = nil,                     -- the ground it last hunted on this trip out
    trips = {},                        -- map -> the seconds, the count, and the HP and MP used of trips out that ended there
    goal = nil,                        -- the wealth up to which it hunts only grounds that pay for themselves (lib.grounds)
    money = { spend = 0, income = 0 }, -- the meso it spends on potions and its kills drop a second on the ground it chose (its forecast)
}

-- The bot chose ground g: what it spends and picks up a second there prices what it pays on its ways
-- (travel.trip) until it chooses again.
function memory.choose(g)
    memory.money = { spend = g.spend, income = g.income }
end

-- A trip out starts when the bot first hunts on what it bought in town.
function memory.start_trip(s)
    if memory.out_since == nil then
        memory.out_since = s.now
        memory.out_held = { hp = bag.held(s, "hp"), mp = bag.held(s, "mp") }
    end
    memory.out_map = s.map
end

-- A trip out ends, by coming back to town or by dying: the potions it drank count toward what it uses up there.
function memory.end_trip(s)
    if memory.out_since ~= nil then
        local trip = memory.trips[memory.out_map] or { seconds = 0, count = 0, hp = 0, mp = 0 }
        trip.seconds = trip.seconds + s.now - memory.out_since
        trip.count = trip.count + 1
        for _, stat in ipairs({ "hp", "mp" }) do
            trip[stat] = trip[stat] + math.max(memory.out_held[stat] - bag.held(s, stat), 0)
        end
        memory.trips[memory.out_map] = trip
    end
    memory.out_since, memory.out_held = nil, nil
    memory.out_map = nil
end

-- How much HP or MP (stat) the potions filled a second of the trips out that ended on ground `map`, or nil before one
-- did.
function memory.use_rate(map, stat)
    local trip = memory.trips[map]
    if trip == nil or trip.seconds <= 0 then
        return nil
    end
    return trip[stat] / trip.seconds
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

-- How many deaths showed a map too hard: the bot's own when solo, every member's in a party.
function memory.hardness(s, map)
    if s.party ~= nil then
        return s.party.hard[map] or 0
    end
    return memory.deaths[map] or 0
end

-- A death means the map was too hard or the bot went out short. Dying with potions left, or after the potions bought
-- in town ran out within SHORT_TRIP, marks the map where it died too hard (a ground that burns potions that fast is
-- not worth the supply). Running out after a long trip ends the trip, whose use sets what the bot carries next time.
local function review_death(s)
    local lasted = memory.out_since ~= nil and s.now - memory.out_since or nil
    memory.end_trip(s)
    local left = bag.drinks(s, "hp")
    if left > 2 or (lasted ~= nil and lasted < SHORT_TRIP) then
        if s.party ~= nil then
            tell_hard(s.map)
        else
            memory.deaths[s.map] = (memory.deaths[s.map] or 0) + 1
        end
        log(string.format("died on %d after %ss with %.1f drinks: too hard", s.map,
            tostring(lasted and math.floor(lasted)), left))
    elseif lasted ~= nil then
        log(string.format("died on %d out of potions after %ds", s.map, math.floor(lasted)))
    else
        log(string.format("died on %d on the way with %.1f drinks", s.map, left))
    end
end

-- A death is reviewed; coming back to town ends a trip out.
function memory.observe(s)
    if s.events.dead then
        review_death(s)
    end
    if town_of(s.map) ~= nil then
        memory.end_trip(s)
    end
end

return memory
