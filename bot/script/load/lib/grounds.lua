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

-- What a second on ground g earns the bot before its yield, at what its potions cost it there (travel.drink): the exp
-- (g.exp), the meso it picks up (g.picks) and the meso it spends on potions, stars, bullets and arrows (g.spend), with
-- the HP and MP it uses and how many mobs a crowd there holds. The potions are drunk at the line the ground's hardest blow sets, so the nearer
-- that blow comes to all the bot's HP, the less a drink there fills and the more a point costs; a ground whose town
-- sells no potion for HP or MP earns nothing. Go plays the hunt at the meso of the potions priced in seconds, as the
-- hunt picks its attacks; the exp is what is left of it with that meso paid in meso (value). What the bot found it
-- spends there counts by as much as it knows of it (yielded): the forecast does not see all a hunt meets.
local function forecast_ground(s, g)
    local there = setmetatable({ danger = g.hit, danger_mp = g.mp_hit }, { __index = s })
    g.exp, g.picks, g.spend, g.targets, g.hp_use, g.mp_use = 0, 0, 0, 0, 0, 0
    local way = travel.supply_way(s, g)
    local hp, hp_time = travel.drink(there, g.town, "hp", way)
    local mp, mp_time = travel.drink(there, g.town, "mp", way)
    if hp == nil or mp == nil then
        return
    end
    g.hp_time, g.mp_time = hp_time, mp_time
    local rate, pace, targets, hp_use, mp_use, ammo, picks = forecast(g.map, hp_time, mp_time)
    if rate <= 0 then
        return
    end
    local _, spend, known = yielded(g.map)
    local potions = hp_use * hp.per + mp_use * mp.per
    g.targets, g.picks, g.hp_use, g.mp_use = targets, picks, hp_use, mp_use
    g.exp = 1 / (1 / rate - potions * memory.meso_time / pace)
    g.spend = known * spend + (1 - known) * (potions + ammo)
end

-- What a second of the bot's time on ground g is worth in exp at its yield, a meso it earns there past what it spends
-- being worth that many exp and a meso it lacks costing as many.
local function value(g, meso_worth)
    local yield = yielded(g.map)
    return g.exp * yield + meso_worth * (g.picks * yield - g.spend)
end

-- What ground g leaves the bot of exp and of meso a second, of what is left of it to the bot.
local function earns(g)
    return value(g, 0) * g.left, (g.picks * yielded(g.map) - g.spend) * g.left
end

-- The ground of list worth most at exp and meso of those worths; nil when none is worth any. Each is forecast only
-- while the most it could give (Go's ceiling, at its yield) tops the best found.
local function pick(s, list, exp_worth, meso_worth)
    for _, g in ipairs(list) do
        g.bound = exp_worth * g.most.exp + meso_worth * g.most.meso
    end
    table.sort(list, function(p, q) return p.bound > q.bound end)
    local best, most = nil, 0
    for _, g in ipairs(list) do
        if g.bound <= most then
            break
        end
        if g.exp == nil then
            forecast_ground(s, g)
            g.share, g.left = left(s, g)
        end
        local exp, meso = earns(g)
        local worth = exp_worth * exp + meso_worth * meso
        if worth > most then
            best, most = g, worth
        end
    end
    return best, most
end

-- The grounds the bot lives on, and the exp a meso is worth to it. A bot that hunts the ground of most exp and loses
-- meso there earns it back on another, so what counts is the exp of the two together, each for the share of the time
-- that leaves its meso even: a meso is worth what makes the two worth the same, and no third is worth more than they
-- are at that. The first is the one of more exp; the second, the payer, is nil where the first pays for itself or no
-- ground pays, and a meso is worth nothing then.
local function living(s, list)
    local best = pick(s, list, 1, 0)
    if best == nil then
        return nil, nil, 0
    end
    local best_exp, best_meso = earns(best)
    local payer = best_meso < 0 and pick(s, list, 0, 1) or nil
    if payer == nil then
        return best, nil, 0
    end
    while true do
        local exp, meso = earns(payer)
        local worth = (best_exp - exp) / (meso - best_meso)
        local g, most = pick(s, list, 1, worth)
        -- The margin is the rounding of the two sums.
        if most <= (exp + worth * meso) * (1 + 1e-9) then
            return best, payer, worth
        end
        local g_exp, g_meso = earns(g)
        if g_meso < 0 then
            best, best_exp, best_meso = g, g_exp, g_meso
        else
            payer = g
        end
    end
end

-- Whether the ground the bot scored next best is worth more to it by now than ground g, at what each yields after the
-- hunting since: on g it has no way left to go.
function grounds_lib.outdone(s, g)
    local rival = g.rival
    return rival ~= nil and
        value(g, g.meso_worth) * (s.map == g.map and g.share or g.left) < value(rival, g.meso_worth) * rival.left
end

-- The ground the bot goes to, with how long its trips out there lasted when chosen: of the two it lives on, the one of
-- more exp, as a player spends meso on exp. It leaves that one at a floor (g.floor), before its meso and potions are
-- gone: the potions it starts on at the payer. At the floor it goes to the payer, and stays until it has what half an
-- hour (bag.STOCK) of the first would cost it (memory.goal).
function grounds_lib.choose(s)
    local list = offered(s)
    for _, g in ipairs(list) do
        local exp, meso = ceiling(g.map)
        local yield = yielded(g.map)
        g.most = { exp = exp * yield, meso = meso * yield }
    end
    local best, payer, worth = living(s, list)
    if best == nil then
        memory.goal = nil
        return nil
    end
    if payer == nil then
        memory.goal = nil
    else
        local floor = START * math.min(payer.spend, best.spend) / bag.SPEND
        local goal = floor + bag.STOCK * (best.spend - best.picks * yielded(best.map))
        if s.wealth <= floor or memory.goal ~= nil and s.wealth < goal then
            memory.goal = goal
            best, payer = payer, best
        else
            memory.goal = nil
            best.floor = floor
        end
    end
    -- The ground it scored next best of those it forecast, the other it lives on aside: that one is worth as much.
    for _, g in ipairs(list) do
        if g.exp ~= nil and g.map ~= best.map and (payer == nil or g.map ~= payer.map)
            and (best.rival == nil or value(g, worth) * g.left > value(best.rival, worth) * best.rival.left) then
            best.rival = g
        end
    end
    best.meso_worth = worth
    best.trip = memory.trip_seconds(best.map)
    -- The hunt prices its potions at what a meso is worth now.
    memory.meso_time = worth / value(best, worth)
    forecast_ground(s, best)
    log(string.format(
        "ground %d lv%.1f rate %.0f yield %.2f targets %.1f mp_time %.4f hp_time %.4f spend %.0f income %.0f room %d others %d score %.0f next %d wealth %d floor %d goal %d payer %d worth %.3f",
        best.map, best.level, best.exp, yielded(best.map), best.targets, best.mp_time, best.hp_time, best.spend,
        best.picks * yielded(best.map), best.room, best.others, value(best, worth) * best.left,
        best.rival and best.rival.map or 0, s.wealth, best.floor or 0, memory.goal or 0, payer and payer.map or 0, worth))
    return best
end

-- The ground on map `map`, as the bot would see it, forecast at the prices there.
function grounds_lib.find(s, map)
    for _, g in ipairs(grounds(0, 300, s.map)) do
        if g.map == map then
            forecast_ground(s, g)
            return g
        end
    end
    return nil
end

return grounds_lib
