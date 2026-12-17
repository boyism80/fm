-- Hunting grounds the bot can reach and how well it would do on each.

local bag = require("lib.bag")
local memory = require("lib.memory")
local travel = require("lib.travel")

-- How far above its own level the bot weighs grounds. Every ground below is weighed by what it earns there: a frail
-- bot finds no ground near its level where the hardest blow leaves it its drink line, a bot past the highest grounds
-- it can reach (the Temple of Time opens only by quests) hunts the highest there are, and a ground of weaker mobs it
-- kills in one strike may earn more than one of mobs nearer its level.
local ABOVE = 3

-- The seconds the bot could still hunt on what it has as it leaves a ground that loses it meso for one that pays.
local START = 600

local grounds_lib = {}

-- What of ground g's value is left to the bot: the part of the horizon the way there leaves. The ways back to town and
-- out again for potions are in the price of the HP and MP the forecast spends (travel.drink), the same on every ground,
-- and the bots that hunt it already are in the forecast.
local function left(s, g)
    local seconds
    if g.voyages ~= nil then
        seconds = travel.voyage_seconds(s, g.voyages, g.map, g.town)
    else
        seconds = travel.trip(s, s.map, g.map, g.town)
    end
    return 1 - math.min(seconds or travel.HORIZON, travel.HORIZON) / travel.HORIZON
end

-- The grounds of levels lo to hi the bot can get to: those it can walk to, those the towns of the return scrolls it
-- carries open, and those across the sea, which weigh a voyage more (g.voyages).
local function within(s, lo, hi)
    local list, seen = {}, {}
    for _, g in ipairs(grounds(lo, hi, s.map)) do
        seen[g.map] = true
        list[#list + 1] = g
    end
    for id, n in pairs(s.items) do
        local town = n > 0 and scroll_town(id, s.map) or nil
        if town ~= nil then
            for _, g in ipairs(grounds(lo, hi, town)) do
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
        for _, g in ipairs(grounds(lo, hi, dock)) do
            if not seen[g.map] and route(dock, g.map) ~= nil then
                seen[g.map] = true
                g.voyages = voyages
                list[#list + 1] = g
            end
        end
    end
    return list
end

-- The ground on map `map`, of any level, with the way the bot gets there; nil when none leads there.
local function at(s, map)
    for _, g in ipairs(within(s, 0, 300)) do
        if g.map == map then
            return g
        end
    end
    return nil
end

-- The grounds a bot that chooses weighs: every ground up to ABOVE its level where its hunt did not fail lately, each with
-- the most it could give (Go's ceiling, at its yield).
local function free(s)
    local list = {}
    for _, g in ipairs(within(s, 1, s.level + ABOVE)) do
        if not blocked({ kind = "hunt", map = g.map }) then
            list[#list + 1] = g
        end
    end
    for _, g in ipairs(list) do
        local exp, meso = ceiling(g.map)
        local yield = yielded(g.map)
        g.most = { exp = exp * yield, meso = meso * yield }
    end
    return list
end

-- The seconds an exp takes at `rate`; none earns no exp at all.
local function per_exp(rate)
    return rate > 0 and 1 / rate or math.huge
end

-- What a second on ground g earns the bot before its yield, at what its potions cost it there (travel.drinks): the exp
-- (g.exp), the meso it picks up (g.picks) and the meso it spends on potions, stars, bullets and arrows (g.spend), with
-- the HP and MP it uses and how many mobs a crowd there holds. The potions are drunk at the line the ground's hardest
-- blow sets, so the nearer that blow comes to all the bot's HP, the less a drink there fills and the more a point costs;
-- a ground where the bot has no potion for HP or MP that lasts, of its town's or its own, earns nothing. Go plays the
-- hunt at the meso of the potions priced in seconds, as the hunt picks its attacks; the exp is what is left of it with
-- that meso paid in meso (value). What the bot found it spends there counts by as much as it knows of it (yielded): the
-- forecast does not see all a hunt meets.
--
-- A potion that fills little costs least a point, but the client lets one item use through at a time (USE_GAP), HP and
-- MP alike: where blows come faster than its drinks give back, they wear the bot down to where one kills it, which Go
-- counts (recovery.deaths). A Corsair drank white potions where a blow took 2100 of its 2778 HP and died
-- (docs/bot-history.ko.md 2026-12-16). So the ground is weighed with each potion that could earn more: one that fills
-- more, at most the lap's rate as if no such death came (safe), one that fills no more, no more than the lap's rate, as
-- it spares none of those deaths, either less what it costs more a point over what the lap drinks of it. It buys the
-- best the town sells (g.buys) and drinks the best of all first, one it carries enough of for the hunt there at the
-- rate its trips there spent, or before it knows one, at what the first weighing spends.
local function forecast_ground(s, g)
    local there = travel.there(s, g)
    g.exp, g.picks, g.spend, g.targets, g.hp_use, g.mp_use = 0, 0, 0, 0, 0, 0
    local way = travel.supply_way(s, g)
    g.death_time = travel.trip(s, g.town, g.map, g.town) or 0
    -- The first weighing tells how fast the hunt drinks: at the shop's potion that fills most, or where town sells none,
    -- at what the bot carries that fills most, held then to what lasts at that rate like the rest. It is the one no
    -- potion beats for want of filling: weighed first with the cheapest, a ground where white potions die at every
    -- crowd earned nothing, that cut the search for a better one, and a Marksman went there on white potions anyway and
    -- died (docs/bot-history.ko.md 2026-12-16).
    local firsts = {}
    for _, stat in ipairs({ "hp", "mp" }) do
        local list = travel.drinks(there, g.town, stat, way, math.huge)
        if #list == 0 then
            list = travel.drinks(there, g.town, stat, way, 0)
        end
        firsts[stat] = list[#list]
    end
    if firsts.hp == nil or firsts.mp == nil then
        return
    end
    local function weigh(hp, mp)
        local f = { hp = hp, mp = mp }
        f.rate, f.pace, f.targets, f.hp_use, f.mp_use, f.ammo, f.picks, f.safe =
            forecast(g.map, hp.time, mp.time, g.death_time, hp.pot.gain, mp.pot.gain)
        return f
    end
    local best = weigh(firsts.hp, firsts.mp)
    local options = {}
    for _, stat in ipairs({ "hp", "mp" }) do
        options[stat] = travel.drinks(there, g.town, stat, way, memory.use_rate(g.map, stat) or best[stat .. "_use"])
    end
    if #options.hp == 0 or #options.mp == 0 then
        return
    end
    local buys = { hp = best, mp = best }
    local function lasts(f)
        local function among(stat)
            for _, o in ipairs(options[stat]) do
                if o.pot.id == f[stat].pot.id then
                    return true
                end
            end
            return false
        end
        return among("hp") and among("mp")
    end
    local hp, mp = options.hp[1], options.mp[1]
    if hp.pot.id ~= best.hp.pot.id or mp.pot.id ~= best.mp.pot.id then
        local f = weigh(hp, mp)
        for _, stat in ipairs({ "hp", "mp" }) do
            if f[stat].sold and f.rate > buys[stat].rate then
                buys[stat] = f
            end
        end
        if f.rate > best.rate or not lasts(best) then
            best = f
        end
    end
    if best.pace > 0 and best.safe > 0 then
        for _, stat in ipairs({ "hp", "mp" }) do
            for _, o in ipairs(options[stat]) do
                local top = o.pot.gain > best[stat].pot.gain and best.safe or best.rate
                local dearer = best[stat .. "_use"] * (o.time - best[stat].time) / best.pace
                if o.pot.id ~= best[stat].pot.id and per_exp(top) + dearer < per_exp(best.rate) then
                    local f = weigh(stat == "hp" and o or best.hp, stat == "mp" and o or best.mp)
                    if o.sold and f.rate > buys[stat].rate then
                        buys[stat] = f
                    end
                    if f.rate > best.rate then
                        best = f
                    end
                end
            end
        end
    end
    hp, mp = best.hp.pot, best.mp.pot
    g.hp_time, g.mp_time, g.hp_gain, g.mp_gain = best.hp.time, best.mp.time, hp.gain, mp.gain
    g.buys = { hp = buys.hp.hp.pot.id, mp = buys.mp.mp.pot.id }
    g.drinks = { hp = { hp.id, g.buys.hp }, mp = { mp.id, g.buys.mp } }
    if best.rate <= 0 then
        return
    end
    local _, spend, known = yielded(g.map)
    local potions = best.hp_use * hp.per + best.mp_use * mp.per
    g.targets, g.picks, g.hp_use, g.mp_use = best.targets, best.picks, best.hp_use, best.mp_use
    g.exp = 1 / (1 / best.rate - potions * memory.meso_time / best.pace)
    g.spend = known * spend + (1 - known) * (potions + best.ammo)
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
            g.left = left(s, g)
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
        value(g, g.meso_worth) * (s.map == g.map and 1 or g.left) < value(rival, g.meso_worth) * rival.left
end

-- The seconds the bot could hunt on what it has, all but what it owes, on whichever of the two grounds it lives on
-- (`purse.grounds`) it lasts longer on: what it keeps past that is meso that earns it no exp, which costs it more than
-- the short trips out of a bot near the end of what it has (docs/bot-history.ko.md 2026-12-11).
local function lasts(s, purse)
    local most = 0
    for _, g in ipairs(purse.grounds) do
        most = math.max(most, bag.lasts(travel.there(s, g), g.needs, purse.owes))
    end
    return most
end

-- Whether what the bot has is down to where it leaves ground g for the one that pays (g.purse), and whether it has what
-- it went there for (memory.goal).
function grounds_lib.drained(s, g)
    return g.purse ~= nil and lasts(s, g.purse) <= START
end

function grounds_lib.saved(s)
    return memory.goal ~= nil and lasts(s, memory.goal) >= START
end

-- The ground the bot goes to, with how long its trips out there lasted when chosen: of the two it lives on, the one of
-- more exp, as a player spends meso on exp. It leaves that one while what it has still lasts it START to hunt on, and
-- goes to the payer until it has that and what half an hour (bag.STOCK) of the first loses it (memory.goal).
function grounds_lib.choose(s)
    local list = free(s)
    local best, payer, worth = living(s, list)
    -- The ground the profile pins (GROUND) is where the bot hunts, whatever it would make of it, and it goes to no other
    -- to earn meso; a meso is worth to it what it is to a bot that chooses. Priced by the pinned ground alone, which
    -- pays no other, a meso was worth nothing, and a Hero 125 in the simulator priced a blow at a tenth of a live bot's
    -- and struck in the air three times as often (docs/bot-history.ko.md 2026-12-17).
    if GROUND ~= 0 then
        local g = at(s, GROUND)
        if g == nil then
            return nil
        end
        forecast_ground(s, g)
        g.left = left(s, g)
        if earns(g) <= 0 then
            return nil
        end
        best, payer, list = g, nil, { g }
    end
    local saving = memory.goal ~= nil
    memory.goal = nil
    if best == nil then
        return nil
    end
    if payer ~= nil then
        best.needs, payer.needs = travel.needs(s, best, best.town), travel.needs(s, payer, payer.town)
        best.purse = { grounds = { best, payer }, owes = 0 }
        memory.goal = { grounds = { best, payer }, owes = bag.STOCK * (best.spend - best.picks * yielded(best.map)) }
        if grounds_lib.drained(s, best) or saving and not grounds_lib.saved(s) then
            best.purse = nil
            best, payer = payer, best
        else
            memory.goal = nil
        end
    end
    -- The ground it scored next best of those it forecast, the other it lives on aside: that one is worth as much. Where
    -- it lives on two, the rival is one that would take the place of the ground it goes to, as living has it: one that
    -- loses meso where that one does, one that pays where that one pays. A ground that pays outscored the one of more
    -- exp by the meso it earns, and held against that one at the worth of a meso it outdid it seconds after each choice;
    -- living chose the same pair again, 60 times in 10 minutes (docs/bot-history.ko.md 2026-12-16).
    local function pays(g)
        local _, meso = earns(g)
        return meso >= 0
    end
    for _, g in ipairs(list) do
        if g.exp ~= nil and g.map ~= best.map and (payer == nil or g.map ~= payer.map and pays(g) == pays(best))
            and (best.rival == nil or value(g, worth) * g.left > value(best.rival, worth) * best.rival.left) then
            best.rival = g
        end
    end
    best.meso_worth = worth
    best.trip = memory.trip_seconds(best.map)
    -- The hunt prices its potions at what a meso is worth now, and so does the ground it is held against (outdone):
    -- weighed at the prices before, a Bishop's rival outdid its ground seconds after each choice, which chose the same
    -- ground again, 60 times in 10 minutes (docs/bot-history.ko.md 2026-12-16).
    memory.meso_time = worth / value(best, worth)
    forecast_ground(s, best)
    if best.rival ~= nil then
        forecast_ground(s, best.rival)
        best.rival.left = left(s, best.rival)
    end
    best.needs = travel.needs(s, best, best.town)
    log(string.format(
        "ground %d lv%.1f rate %.0f yield %.2f targets %.1f mp_time %.4f hp_time %.4f spend %.0f income %.0f hunters %d score %.0f next %d wealth %d meso %d lasts %.0f owes %.0f payer %d worth %.3f",
        best.map, best.level, best.exp, yielded(best.map), best.targets, best.mp_time, best.hp_time, best.spend,
        best.picks * yielded(best.map), best.hunters, value(best, worth) * best.left,
        best.rival and best.rival.map or 0, bag.wealth(s), s.meso,
        math.min(bag.lasts(travel.there(s, best), best.needs), travel.HORIZON * 3), memory.goal and memory.goal.owes or 0,
        payer and payer.map or 0, worth))
    return best
end

-- The ground on map `map`, as the bot would see it, forecast at the prices there; nil when no way leads there.
function grounds_lib.find(s, map)
    local g = at(s, map)
    if g ~= nil then
        forecast_ground(s, g)
        g.needs = travel.needs(s, g, g.town)
    end
    return g
end

return grounds_lib
