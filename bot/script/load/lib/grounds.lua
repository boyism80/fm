-- Hunting grounds the bot can reach and how well it would do on each.

local bag = require("lib.bag")
local memory = require("lib.memory")
local travel = require("lib.travel")

-- How far above its own level the bot weighs grounds. Every ground below is weighed by what it earns there: a frail
-- bot finds no ground near its level where the hardest blow leaves it its drink line, a bot past the highest grounds
-- it can reach (the Temple of Time opens only by quests) hunts the highest there are, and a ground of weaker mobs it
-- kills in one strike may earn more than one of mobs nearer its level.
local ABOVE = 3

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
    for _, voyages in ipairs(travel.lands(s, s.map)) do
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

-- The grounds a bot that chooses weighs at a level: every ground up to ABOVE it where its hunt did not fail lately, each
-- with the most it could give (Go's ceiling, at its yield), the most exp first.
local function free(s, level)
    local list = {}
    for _, g in ipairs(within(s, 1, level + ABOVE)) do
        if not blocked({ kind = "hunt", map = g.map }) then
            list[#list + 1] = g
        end
    end
    for _, g in ipairs(list) do
        local exp = ceiling(g.map)
        g.most = { exp = exp * yielded(g.map) }
    end
    table.sort(list, function(p, q) return p.most.exp > q.most.exp end)
    return list
end

-- The seconds an exp takes at `rate`; none earns no exp at all.
local function per_exp(rate)
    return rate > 0 and 1 / rate or math.huge
end

-- What a second on ground g earns the bot before its yield, at what its potions cost it there (travel.drinks): the exp
-- (g.exp), the meso it picks up (g.picks) and the meso it spends on potions (g.potions) and on stars, bullets and arrows
-- (g.ammo), with the HP and MP it uses and how many mobs a crowd there holds. The potions are drunk at the line the ground's hardest
-- blow sets, so the nearer that blow comes to all the bot's HP, the less a drink there fills and the more a point costs;
-- a ground where the bot has no potion for HP or MP that lasts, of its town's or its own, earns nothing. Go plays the
-- hunt at the meso of the potions priced in seconds, as the hunt picks its attacks; the exp is what is left of it with
-- that meso paid in meso (value).
--
-- A potion that fills little costs least a point, but the client lets one item use through at a time (USE_GAP), HP and
-- MP alike: where blows come faster than its drinks give back, they wear the bot down to where one kills it, which Go
-- counts (recovery.deaths). A Corsair drank white potions where a blow took 2100 of its 2778 HP and died
-- (docs/bot-history.ko.md 2026-12-16). So the ground is weighed with each potion that could earn more: one that fills
-- more, at most the lap's rate as if no such death came (safe), one that fills no more, no more than the lap's rate, as
-- it spares none of those deaths, either less what it costs more a point over what the lap drinks of it. It buys the
-- best the town sells (g.buys) and drinks the best of all first, one it carries enough of for the hunt there at the
-- rate its trips there spent, or before it knows one, at what the first weighing spends. Told a level above the bot's, it
-- weighs the ground as the bot will find it at that level.
local function forecast_ground(s, g, level)
    local there = travel.there(s, g)
    g.exp, g.raw, g.picks, g.potions, g.ammo, g.targets, g.hp_use, g.mp_use = 0, 0, 0, 0, 0, 0, 0, 0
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
            forecast(g.map, hp.time, mp.time, g.death_time, hp.pot.gain, mp.pot.gain, 0, level)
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
    g.potions = best.hp_use * hp.per + best.mp_use * mp.per
    g.hp_per, g.mp_per, g.pace, g.ammo = hp.per, mp.per, best.pace, best.ammo
    g.targets, g.picks, g.hp_use, g.mp_use = best.targets, best.picks, best.hp_use, best.mp_use
    g.raw = best.rate
    g.exp = 1 / (1 / best.rate - g.potions * memory.meso_time / best.pace)
end

-- The meso a second the bot spends on ground g: the potions of the forecast by how much of them a hunt there drinks
-- (Go's potionYield), and what it fires.
local function spent(g)
    return g.potions * potion_yield(g.map) + g.ammo
end

-- The seconds of hunting a meso may be worth to the bot, least first: what it searches for the least it affords
-- (planned), four to each power of ten.
local PRICES = {}
for i = -24, -4 do
    PRICES[#PRICES + 1] = 10 ^ (i / 4)
end

-- The bot looks ahead this many levels at a time, to the most a character has.
local STEP, TOP = 5, 200

-- What a second on a ground that earns exp and meso is worth at the price of a meso: the exp, less the time it takes to
-- earn back the meso it loses. One it gains adds nothing, as it is no reason to stay on a ground of less exp.
local function worth(exp, meso, price)
    return exp / (1 + price * math.max(-meso, 0))
end

-- What ground g, as last forecast, is worth a second to the bot at its yield, of what is left of it to the bot.
local function earns(g)
    local yield = yielded(g.map)
    return worth(g.exp * yield, g.picks * yield - spent(g), memory.meso_time) * g.left
end

-- What the bot will earn at a level on each ground of list with a meso at price (map, exp, meso), without those that
-- give less exp at most (Go's ceiling, at its yield) than one that pays for itself, or than what one weighed is worth
-- at the price: the best, or at the bot's level, where the two best are held against each other (planned), the second.
-- The price is the one the bot would hunt at, as it picks its potions and how much it lets itself be hit by it: held to
-- a few prices instead, a ground could cut its loss only by giving way to a lower one, the least price that let it pay
-- was where the two came even, and the bot then drank at that price. A yield 23% lower raised it from 0.001 to 0.056,
-- and a Night Lord 150 bought red potions for its 5000 HP ones on the same ground at half the exp
-- (docs/bot-history.ko.md 2026-12-21). A level to come is weighed once at a price: the bot that has the next level
-- still grows into the same one (Go's matured).
local ahead = {}
local function outlook(s, list, level, price)
    local rows = level > s.level and ahead[level] and ahead[level][price] or nil
    if rows ~= nil then
        return rows
    end
    rows = {}
    local paid, best, second = 0, 0, 0
    memory.meso_time = price
    for _, g in ipairs(list) do
        if g.most.exp <= math.max(paid, level == s.level and second or best) then
            break
        end
        forecast_ground(s, g, level > s.level and level or nil)
        local yield = yielded(g.map)
        local exp, meso = g.exp * yield, g.picks * yield - spent(g)
        if level == s.level then
            g.left = left(s, g)
            exp = exp * g.left
        end
        if exp > 0 then
            rows[#rows + 1] = { g = g, exp = exp, meso = meso }
            if meso >= 0 then
                paid = math.max(paid, exp)
            end
            local w = worth(exp, meso, price)
            if w > best then
                best, second = w, best
            elseif w > second then
                second = w
            end
        end
    end
    if level > s.level then
        ahead[level] = ahead[level] or {}
        ahead[level][price] = rows
    end
    return rows
end

-- The row of most worth at the price, and the one of most worth on another ground.
local function pick(rows, price)
    local best, rival
    for _, r in ipairs(rows) do
        local w = worth(r.exp, r.meso, price)
        if best == nil or w > worth(best.exp, best.meso, price) then
            if best ~= nil and best.g ~= r.g then
                rival = best
            end
            best = r
        elseif r.g ~= best.g and (rival == nil or w > worth(rival.exp, rival.meso, price)) then
            rival = r
        end
    end
    return best, rival
end

-- The ground the bot hunts, and the seconds of hunting a meso is worth to it (memory.meso_time). A player knows the
-- level from which its hunt pays, as a Bishop's does once Genesis is at its most, and bears a loss until then as far as
-- its meso lasts: the longer the way there, the less it can lose on it. So the bot looks ahead level by level at the
-- ground it would hunt at a price of a meso, until the level where that ground pays for itself, and adds up what the
-- exp until then costs it. The least price at which its meso covers that is what a meso is worth to it: it hunts the
-- ground of most exp it can afford, at a loss near such a level or with much meso, and one that pays for itself where
-- no such level comes before its meso runs out. Where none pays, the dearest price holds it to the least loss an exp.
local function planned(s, list)
    local was = memory.meso_time
    local now = {}
    now[PRICES[1]] = outlook(s, list, s.level, PRICES[1])
    if #now[PRICES[1]] == 0 then
        memory.meso_time = was
        return nil, 0
    end
    -- What the bot loses until its hunt pays at the price, nil where its meso does not last, and the level it pays from.
    local function borne(price)
        now[price] = now[price] or outlook(s, list, s.level, price)
        local lost, from = 0, s.level
        while from < TOP do
            local to = (math.floor(from / STEP) + 1) * STEP
            local row = pick(from == s.level and now[price] or outlook(s, free(s, from), from, price), price)
            if row == nil or row.meso >= 0 then
                return row ~= nil and lost or nil, from
            end
            lost = lost - row.meso * (exp_until(to) - exp_until(from)) / row.exp
            if lost > bag.outlay(s) then
                return nil, from
            end
            from = to
        end
        return lost, TOP
    end
    -- The dearer a meso, the less the bot loses, so the least price its meso covers is searched by halves, the least
    -- first, as most bots afford it. A bot that planned before starts from the price it hunts at, which one plan seldom
    -- moves far from the last: it steps from there, each step twice the last, until it has a price its meso covers and
    -- one it does not, and halves between them. Where none is covered, the dearest holds.
    local cheap, dear = 0, #PRICES
    local lost, pays
    local function try(i)
        local l, p = borne(PRICES[i])
        pays = p
        if l == nil then
            cheap = i
            return
        end
        dear, lost = i, l
    end
    local from = 1
    for i, price in ipairs(PRICES) do
        if price == was then
            from = i
        end
    end
    try(from)
    local down, step = dear == from, 1
    while from > 1 and dear - cheap > 1 do
        local i = down and math.max(dear - step, cheap + 1) or math.min(cheap + step, dear - 1)
        try(i)
        if down == (cheap == i) then
            break
        end
        step = step * 2
    end
    while dear - cheap > 1 do
        try(math.floor((cheap + dear) / 2))
    end
    local price = PRICES[dear]
    -- The two best are weighed again at the price itself, as the bot holds the one against the other from here on
    -- (outdone).
    memory.meso_time = price
    local first, second = pick(now[price] or outlook(s, list, s.level, price), price)
    if first == nil then
        memory.meso_time = was
        return nil, 0
    end
    local best, rival = first.g, second and second.g or nil
    forecast_ground(s, best)
    if rival ~= nil then
        forecast_ground(s, rival)
        if earns(rival) > earns(best) then
            best, rival = rival, best
        end
    end
    best.rival = rival
    log(string.format("plan: pays from level %d, %.0f meso lost until then of %.0f", pays or 0, lost or 0, bag.outlay(s)))
    return best, price
end

-- Whether the ground the bot scored next best (planned) is worth more by now than ground g, at what each yields after
-- the hunting since: on g it has no way left to go.
function grounds_lib.outdone(s, g)
    local rival = g.rival
    if rival == nil then
        return false
    end
    return earns(g) / (s.map == g.map and g.left or 1) < earns(rival)
end

-- The attack potion the bot keeps up on ground g (g.boost), of those its town sells that add to its hits (Go's boost):
-- the one that leaves it most exp a second, its meso paid at the price of a meso there as the HP and MP potions are.
-- None when none earns more than going without. It is weighed once for the ground chosen: each potion is one more forecast.
local function keep_boost(g)
    g.boost = nil
    if g.raw <= 0 then
        return
    end
    local mt = memory.meso_time
    local top = g.exp
    for _, sh in ipairs(shops(g.town)) do
        for id, price in pairs(sh.items) do
            local attack, seconds = boost(id)
            if price > 0 and attack > 0 and seconds > 0 then
                local f = {}
                f.rate, f.pace, f.targets, f.hp_use, f.mp_use, f.ammo, f.picks =
                    forecast(g.map, g.hp_time, g.mp_time, g.death_time, g.hp_gain, g.mp_gain, attack)
                local potions = f.hp_use * g.hp_per + f.mp_use * g.mp_per + price / seconds
                local exp = f.rate > 0 and 1 / (1 / f.rate - potions * mt / f.pace) or 0
                if exp > top then
                    top = exp
                    g.boost = { id = id, attack = attack, seconds = seconds, price = price }
                    g.exp, g.raw, g.pace, g.picks, g.targets, g.hp_use, g.mp_use = exp, f.rate, f.pace, f.picks,
                        f.targets, f.hp_use, f.mp_use
                    g.potions, g.ammo = potions, f.ammo
                end
            end
        end
    end
end

-- The ground the bot goes to (planned), with how long its trips out there lasted when chosen.
function grounds_lib.choose(s)
    -- A profile that pins the worth of a meso too (MESO_TIME) leaves the bot nothing to choose.
    local best, price
    if GROUND ~= 0 and MESO_TIME > 0 then
        memory.meso_time, price = MESO_TIME, MESO_TIME
    else
        best, price = planned(s, free(s, s.level))
    end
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
        if g.buys == nil then
            return nil
        end
        best = g
    end
    if best == nil then
        return nil
    end
    keep_boost(best)
    best.trip = memory.trip_seconds(best.map)
    best.needs = travel.needs(s, best, best.town)
    log(string.format(
        "ground %d lv%.1f rate %.0f yield %.2f targets %.1f mp_time %.4f hp_time %.4f spend %.0f income %.0f hunters %d score %.0f next %d wealth %d meso %d lasts %.0f meso_time %.5f boost %d",
        best.map, best.level, best.exp, yielded(best.map), best.targets, best.mp_time, best.hp_time, spent(best),
        best.picks * yielded(best.map), best.hunters, earns(best),
        best.rival and best.rival.map or 0, bag.wealth(s), s.meso,
        math.min(bag.lasts(travel.there(s, best), best.needs), travel.HORIZON * 3), price,
        best.boost and best.boost.id or 0))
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
