-- Hunting grounds the bot can reach and how well it would do on each.

local bag = require("lib.bag")
local memory = require("lib.memory")
local travel = require("lib.travel")

-- How far above its own level the bot weighs grounds. Every ground below is weighed by what it earns there: a frail
-- bot finds no ground near its level where the hardest blow leaves it its drink line, a bot past the highest grounds
-- it can reach (the Temple of Time opens only by quests) hunts the highest there are, and a ground of weaker mobs it
-- kills in one strike may earn more than one of mobs nearer its level.
local ABOVE = 3

-- How long the bot hunts a ground before what that yielded counts in how it weighs the ground.
local LEARNED = 60 -- seconds

-- What the best ground the bot could pick is worth in its score, with its mobs all to itself.
local WORTH = 30

local grounds_lib = {}

-- Whether the bot would hunt ground g at all: not where it failed lately, and not where the hardest blow would keep it
-- drinking near the top of its HP or MP.
local function fits(s, g)
    if blocked({ kind = "hunt", map = g.map }) then
        return false
    end
    -- The bot drinks before the hardest blow there could kill it; a ground that would keep it drinking near the top
    -- is no ground for it.
    return bag.band(s, "hp", g.hit).low <= bag.HIGHEST_LINE and bag.band(s, "mp", g.mp_hit).low <= bag.HIGHEST_LINE
end

-- How well the bot does on a ground: the exp a second Go forecasts it earns there (a lap of the map's crowds with its
-- best attack on each, the walks between them by the route graph, the blows it takes, the MP and HP they all spend at
-- their price there, and the map's refill) against the best ground it could pick, cut to its share of the mobs the map
-- keeps alive among the bots there and the deaths it had there.
local function score(s, g, top_rate)
    -- The mobs the map keeps alive are shared by the bots that chose it on the bot's channel (others): a bot fills its
    -- swing only with as many again coming back from the respawn, and with fewer it walks and waits.
    local share = math.min(1, g.room / (g.others + 1) / (2 * math.max(g.targets, 1)))
    local worth = g.rate / top_rate * WORTH * share
    local sc = worth - memory.hardness(s, g.map) * 15
    local seconds
    if g.voyages ~= nil then
        seconds = travel.voyage_seconds(s, g.voyages, g.map, g.town)
    else
        seconds = travel.trip(s, s.map, g.map, g.town)
    end
    if seconds == nil then
        return nil
    end
    -- The way there takes its seconds of the horizon. The ways back to town and out again for potions are in the
    -- price of the HP and MP the forecast spends (travel.drink), the same on every ground.
    return sc - worth * math.min(seconds, travel.HORIZON) / travel.HORIZON
end

-- Grounds the bot can walk to, grounds the towns of the return scrolls it carries open, and grounds across the sea,
-- which weigh a voyage more.
local function candidates(s)
    local list, seen = {}, {}
    for _, g in ipairs(grounds(1, s.level + ABOVE, s.map)) do
        seen[g.map] = true
        list[#list + 1] = g
    end
    for id, n in pairs(s.items) do
        local town = n > 0 and scroll_town(id, s.map) or nil
        if town ~= nil then
            for _, g in ipairs(grounds(1, s.level + ABOVE, town)) do
                if not seen[g.map] then
                    seen[g.map] = true
                    list[#list + 1] = g
                end
            end
        end
    end
    -- The lands one ship away come before those two away, so a ground takes the fewest ships that reach it.
    local lands = {}
    for _, f in ipairs(travel.FERRIES) do
        if s.level >= f.min_level and route(s.map, travel.ferry_gate(f)) ~= nil then
            lands[#lands + 1] = { f }
        end
    end
    for i = 1, #lands do
        local f = lands[i][1]
        for _, g in ipairs(travel.FERRIES) do
            if g.line ~= f.line and s.level >= g.min_level and route(f.dest, travel.ferry_gate(g)) ~= nil then
                lands[#lands + 1] = { f, g }
            end
        end
    end
    for _, voyages in ipairs(lands) do
        local dock = voyages[#voyages].dest
        for _, g in ipairs(grounds(1, s.level + ABOVE, dock)) do
            if not seen[g.map] and route(dock, g.map) ~= nil then
                seen[g.map] = true
                g.voyages = voyages
                list[#list + 1] = g
            end
        end
    end
    return list
end

-- The grounds the bot weighs: the one its profile pins (GROUND), at any level it walks to and whatever the bot would
-- make of it, or the candidate across the sea that it is; or every candidate it would hunt at all.
local function offered(s)
    local list = {}
    if GROUND ~= 0 then
        for _, g in ipairs(grounds(0, 300, s.map)) do
            if g.map == GROUND then
                list[1] = g
                return list
            end
        end
        for _, g in ipairs(candidates(s)) do
            if g.map == GROUND then
                list[1] = g
            end
        end
        return list
    end
    for _, g in ipairs(candidates(s)) do
        if fits(s, g) then
            list[#list + 1] = g
        end
    end
    return list
end

-- How much of its forecasts ground g yields (g.yield), and what the bot spends a second there (returned): what it found
-- there once it hunted g for LEARNED seconds (g.learned), else what its mobs yielded on the grounds it learned (Go's
-- mobs_yielded), and for mobs it has not met what all its grounds yielded together.
local function learn(g)
    local ratio, seconds, spend = yielded(g.map)
    g.learned = seconds >= LEARNED
    g.yield = ratio
    if not g.learned then
        g.yield = mobs_yielded(g.map, LEARNED)
    end
    return spend
end

-- What the bot earns a second on ground g, how many mobs a crowd there holds, the HP and MP it spends, the meso its
-- stars, bullets or arrows cost and the meso its kills drop a second (Go's forecast), at the seconds of hunting a point of HP and of MP costs it there, which the hunt
-- prices its spots and attacks by and the shopping its potions. A point costs the more, the more the bot spends there
-- past what its kills drop (travel.drink): the first forecast, at the price of the potions alone, tells what it spends,
-- and the second is at the price that spend sets. A ground whose town sells no potion for HP or MP earns nothing: the
-- bot could not refill there. A ground the bot hunted for LEARNED seconds earns what it yielded there against what its
-- forecasts promised, its kills there drop that much of what the forecast said, and it spends there what it used up a
-- second (yielded): the forecast does not see all a hunt meets, and the bot goes by what it found there, as a player
-- does. What it picked up there says little: most of what a kill there is worth is gear that drops once in a thousand
-- kills, which minutes of hunting miss or hit. A ground it has not learned it takes at its forecast held to what its
-- mobs yielded elsewhere, which hit as hard and throw the bot as far on every ground they keep, and to what all its
-- grounds yielded for mobs it has not met: the bot tries a ground its forecast rates higher than what it found where it
-- hunted by more than the forecast misses, as a player tries a few before it settles, and passes over one whose mobs
-- it found harder.
local function forecast_ground(s, g)
    g.rate, g.targets, g.hp_use, g.mp_use, g.spend, g.income = 0, 0, 0, 0, 0, 0
    local spend = learn(g)
    local way = travel.supply_way(s, g)
    for _ = 1, 2 do
        local hp, hp_time = travel.drink(s, g, g.town, "hp", way)
        local mp, mp_time = travel.drink(s, g, g.town, "mp", way)
        if hp == nil or mp == nil then
            g.rate = 0
            return
        end
        g.hp_time, g.mp_time = hp_time, mp_time
        g.rate, g.targets, g.hp_use, g.mp_use, g.ammo, g.income = forecast(g.map, hp_time, mp_time)
        g.spend = g.hp_use * hp.per + g.mp_use * mp.per + g.ammo
        g.income = g.income * g.yield
        if g.learned then
            g.spend = spend
        end
    end
    g.rate = g.rate * g.yield
end

-- The ground the bot scores best, with how hard it was and how long its trips out there lasted when chosen. Each
-- ground it would hunt at all is forecast at the prices HP and MP have there, but only while its ceiling (the most exp
-- a second Go finds it can earn there, at its yield) could still change the choice: a ground earns at most its ceiling
-- and scores at most its rate against the best rate, so the grounds whose ceiling tops the best rate found set that
-- rate, and past them a ground is forecast only while its ceiling could outscore the best ground.
function grounds_lib.choose(s)
    local list = offered(s)
    for _, g in ipairs(list) do
        learn(g)
        g.ceiling = ceiling(g.map) * g.yield
    end
    table.sort(list, function(p, q) return p.ceiling > q.ceiling end)

    local weighed, top_rate, i = {}, 0, 1
    while i <= #list and list[i].ceiling > top_rate do
        local g = list[i]
        forecast_ground(s, g)
        if g.rate > 0 then
            weighed[#weighed + 1] = g
            top_rate = math.max(top_rate, g.rate)
        end
        i = i + 1
    end
    if top_rate == 0 then
        return nil
    end

    local best, best_score = nil, nil
    table.sort(weighed, function(p, q) return p.rate > q.rate end)
    for _, g in ipairs(weighed) do
        -- A ground scores at most its worth, and the list goes down by rate: none after this one scores higher.
        if best_score ~= nil and g.rate / top_rate * WORTH <= best_score then
            break
        end
        local sc = score(s, g, top_rate)
        if sc ~= nil and (best_score == nil or sc > best_score) then
            best, best_score = g, sc
        end
    end
    while i <= #list and (best_score == nil or list[i].ceiling / top_rate * WORTH > best_score) do
        local g = list[i]
        forecast_ground(s, g)
        local sc = g.rate > 0 and score(s, g, top_rate) or nil
        if sc ~= nil and (best_score == nil or sc > best_score) then
            best, best_score = g, sc
        end
        i = i + 1
    end
    if best ~= nil then
        best.hard = memory.hardness(s, best.map)
        best.trip = memory.trip_seconds(best.map)
        memory.choose(best)
        log(string.format(
            "ground %d lv%.1f rate %.0f/%.0f yield %.2f targets %.1f mp_time %.4f hp_time %.4f spend %.0f income %.0f room %d others %d score %.1f",
            best.map, best.level, best.rate, top_rate, best.yield, best.targets, best.mp_time, best.hp_time, best.spend,
            best.income, best.room, best.others, best_score))
    end
    return best
end

-- Whether the bot has now hunted ground g for LEARNED seconds while its choice of g did not weigh what that yielded.
function grounds_lib.unweighed(g)
    local _, seconds = yielded(g.map)
    return not g.learned and seconds >= LEARNED
end

-- The ground on map `map`, as the bot would see it, forecast at the prices there.
function grounds_lib.find(s, map)
    for _, g in ipairs(grounds(0, 300, s.map)) do
        if g.map == map then
            forecast_ground(s, g)
            memory.choose(g)
            return g
        end
    end
    return nil
end

return grounds_lib
