local bag = require("lib.bag")

local FIRST_SHOTS = 800

local memory = {
    out_since = nil,
    out_used = nil,
    out_items = nil,
    out_map = nil,
    trips = {},
    meso_time = 0,
}

local function carried(s)
    local items = { projectiles = s.projectiles }
    for _, stat in ipairs({ "hp", "mp" }) do
        for _, p in ipairs(bag.potions(s, stat)) do
            items[p.id] = p.n
        end
    end
    return items
end

function memory.start_trip(s)
    if memory.out_since == nil then
        memory.out_since = s.now
        memory.out_used = { hp = 0, mp = 0, projectiles = 0 }
        memory.out_items = carried(s)
    end
    memory.out_map = s.map
end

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

function memory.use_rate(map, stat)
    local trip = memory.trips[map]
    if trip == nil or trip.seconds <= 0 then
        return nil
    end
    return trip[stat] / trip.seconds
end

function memory.shots(map, seconds)
    local rate = memory.use_rate(map, "projectiles") or 0
    return math.max(math.ceil(rate * seconds), FIRST_SHOTS)
end

function memory.trip_seconds(map)
    local trip = memory.trips[map]
    if trip == nil then
        return nil
    end
    return trip.seconds / trip.count
end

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
