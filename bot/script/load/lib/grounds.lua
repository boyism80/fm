-- Hunting grounds the bot can reach and how well it would do on each.

local bag = require("lib.bag")
local memory = require("lib.memory")
local travel = require("lib.travel")

-- How far above its own level the bot weighs grounds. Every ground below is weighed by what it earns there: a frail
-- bot finds no ground near its level where the hardest blow leaves it its drink line, a bot past the highest grounds
-- it can reach (the Temple of Time opens only by quests) hunts the highest there are, and a ground of weaker mobs it
-- kills in one strike may earn more than one of mobs nearer its level.
local ABOVE = 3

-- The seconds of potions for a ground that pays the bot still has the wealth for as it leaves one that does not.
local START = 600

local grounds_lib = {}

-- What of ground g's value is left to the bot: its share of the mobs the map keeps alive among the bots there on its
-- channel (others), for a bot fills its swing only with as many again coming back from the respawn, and with fewer it
-- walks and waits; and the part of the horizon the way there leaves. The ways back to town and out again for potions
-- are in the price of the HP and MP the forecast spends (travel.drink), the same on every ground. With the share of the
-- mobs alone, what is left once the bot is there.
local function left(s, g)
    local seconds
    if g.voyages ~= nil then
        seconds = travel.voyage_seconds(s, g.voyages, g.map, g.town)
    else
        seconds = travel.trip(s, s.map, g.map, g.town)
    end
    local share = math.min(1, g.room / (g.others + 1) / (2 * math.max(g.targets, 1)))
    return share, share * (1 - math.min(seconds or travel.HORIZON, travel.HORIZON) / travel.HORIZON)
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
-- make of it, or the candidate across the sea that it is; or every candidate where its hunt did not fail lately.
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
        if not blocked({ kind = "hunt", map = g.map }) then
            list[#list + 1] = g
        end
    end
    return list
end

-- What the bot earns a second on ground g before its yield (Go's forecast), how many mobs a crowd there holds, the HP
-- and MP it spends, the meso its stars, bullets or arrows cost and the meso it picks up a second, at the seconds of
-- hunting a point of HP and of MP costs it there, which the hunt prices its spots and attacks by and the shopping its
-- potions. A point costs the more, the more the bot spends there past what its kills drop (travel.drink): the first
-- forecast, at the price of the potions alone, tells what it spends, and the second is at the price that spend sets.
-- The potions are drunk at the line the ground's hardest blow sets, so the nearer that blow comes to all the bot's HP,
-- the less a drink there fills and the more a point costs; a ground whose blow takes it all, or whose town sells no
-- potion for HP or MP, earns nothing: the bot could not keep up there. What it found it spends there counts by as much
-- as it knows of it (yielded): the forecast does not see all a hunt meets.
local function forecast_ground(s, g)
    local there = setmetatable({ danger = g.hit, danger_mp = g.mp_hit }, { __index = s })
    g.rate, g.targets, g.hp_use, g.mp_use, g.spend, g.income = 0, 0, 0, 0, 0, 0
    local _, spend, known = yielded(g.map)
    local way = travel.supply_way(s, g)
    for _ = 1, 2 do
        local hp, hp_time = travel.drink(there, g, g.town, "hp", way)
        local mp, mp_time = travel.drink(there, g, g.town, "mp", way)
        if hp == nil or mp == nil then
            g.rate = 0
            return
        end
        g.hp_time, g.mp_time = hp_time, mp_time
        g.rate, g.targets, g.hp_use, g.mp_use, g.ammo, g.income = forecast(g.map, hp_time, mp_time)
        g.spend = known * spend + (1 - known) * (g.hp_use * hp.per + g.mp_use * mp.per + g.ammo)
        g.picks = g.income
        g.income = g.picks * yielded(g.map)
    end
end

-- What the bot picks a ground for: the exp a second Go forecasts it earns there (a lap of the map's crowds with its
-- best attack on each, the walks between them by the route graph, the blows it takes, the MP and HP they all spend at
-- their price there, and the map's refill), or the meso a second it picks up past what it spends, at a yield.
local AIMS = {
    exp = function(g, yield) return g.rate * yield end,
    meso = function(g, yield) return g.rate > 0 and g.picks * yield - g.spend or 0 end,
}

-- The ground of list the bot scores best for what it is after (aim, of AIMS), with its score, what it earns there
-- at what it yields by now and what of that is left to the bot; nil when none gives it any. The ground it scored next
-- best is kept with it (g.rival). Each ground is forecast at the prices HP and MP have there, but only while the most
-- it could give (Go's ceiling, at its yield) tops the best score found.
local function pick(s, list, aim)
    table.sort(list, function(p, q) return p.most[aim] > q.most[aim] end)
    local best, best_score, rival, rival_score = nil, 0, nil, 0
    for _, g in ipairs(list) do
        if g.most[aim] <= best_score then
            break
        end
        if g.rate == nil then
            forecast_ground(s, g)
            g.share, g.left = left(s, g)
        end
        local score = AIMS[aim](g, yielded(g.map)) * g.left
        -- A ground two towns are near to is on the list for each: it is no rival to itself.
        local same = best ~= nil and g.map == best.map
        if score > best_score then
            if not same then
                rival, rival_score = best, best_score
            end
            best, best_score = g, score
        elseif score > rival_score and not same then
            rival, rival_score = g, score
        end
    end
    if best ~= nil then
        best.aim, best.rival = aim, rival
    end
    return best, best_score
end

-- Whether the ground the bot scored next best is worth more to it by now than ground g, at what each yields after the
-- hunting since: on g it has no way left to go.
function grounds_lib.outdone(s, g)
    local rival = g.rival
    if rival == nil then
        return false
    end
    local value = AIMS[g.aim]
    return value(g, yielded(g.map)) * (s.map == g.map and g.share or g.left) <
        value(rival, yielded(rival.map)) * rival.left
end

-- The ground the bot goes to, with how long its trips out there lasted when chosen. It is the one it scores best for
-- exp, whether that pays for itself or not, as a player spends meso on exp. One that does not pay it leaves at a floor
-- (g.floor), before its meso and potions are gone: the potions it starts on at the ground it scores best for meso,
-- which it looks for only once its wealth is down to those potions here. At the floor it goes to that one, and stays
-- after meso until it has what half an hour (bag.STOCK) of the first would cost it (memory.goal).
function grounds_lib.choose(s)
    local list = offered(s)
    for _, g in ipairs(list) do
        local exp, meso = ceiling(g.map)
        local yield = yielded(g.map)
        g.most = { exp = exp * yield, meso = meso * yield }
    end

    if memory.goal ~= nil and s.wealth >= memory.goal then
        memory.goal = nil
    end
    local best, best_score
    if memory.goal ~= nil then
        best, best_score = pick(s, list, "meso")
    end
    if best == nil then
        best, best_score = pick(s, list, "exp")
        if best ~= nil and best.income < best.spend then
            best.floor = START * best.spend / bag.SPEND
            if s.wealth <= best.floor then
                local payer, payer_score = pick(s, list, "meso")
                best.floor = payer and START * math.min(payer.spend, best.spend) / bag.SPEND
                if payer ~= nil and s.wealth <= best.floor then
                    memory.goal = best.floor + bag.STOCK * (best.spend - best.income)
                    best, best_score = payer, payer_score
                end
            end
        end
    end
    if best ~= nil then
        best.trip = memory.trip_seconds(best.map)
        memory.choose(best)
        log(string.format(
            "ground %d lv%.1f rate %.0f yield %.2f targets %.1f mp_time %.4f hp_time %.4f spend %.0f income %.0f room %d others %d score %.0f next %d wealth %d floor %d goal %d",
            best.map, best.level, best.rate, yielded(best.map), best.targets, best.mp_time, best.hp_time, best.spend,
            best.income, best.room, best.others, best_score, best.rival and best.rival.map or 0, s.wealth,
            best.floor or 0, memory.goal or 0))
    end
    return best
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
