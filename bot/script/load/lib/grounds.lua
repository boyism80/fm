local bag = require("lib.bag")
local memory = require("lib.memory")
local travel = require("lib.travel")

local ABOVE = 3

local grounds_lib = {}

local function left(s, g)
    local seconds
    if g.voyages ~= nil then
        seconds = travel.voyage_seconds(s, g.voyages, g.map, g.town)
    else
        seconds = travel.trip(s, s.map, g.map, g.town)
    end
    return 1 - math.min(seconds or travel.HORIZON, travel.HORIZON) / travel.HORIZON
end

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

local function at(s, map)
    for _, g in ipairs(within(s, 0, 300)) do
        if g.map == map then
            return g
        end
    end
    return nil
end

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

local function per_exp(rate)
    return rate > 0 and 1 / rate or math.huge
end

local function forecast_ground(s, g, level)
    local there = travel.there(s, g)
    g.exp, g.raw, g.picks, g.potions, g.ammo, g.targets, g.hp_use, g.mp_use, g.blow_time = 0, 0, 0, 0, 0, 0, 0, 0, 0
    local way = travel.supply_way(s, g)
    g.death_time = travel.trip(s, g.town, g.map, g.town) or 0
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
        f.rate, f.pace, f.targets, f.hp_use, f.mp_use, f.ammo, f.picks, f.safe, f.blow_time =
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
    g.blow_time = best.blow_time
    g.raw = best.rate
    g.exp = 1 / (1 / best.rate - g.potions * memory.meso_time / best.pace)
end

local function spent(g)
    return g.potions * potion_yield(g.map) + g.ammo
end

local PRICES = {}
for i = -24, -4 do
    PRICES[#PRICES + 1] = 10 ^ (i / 4)
end

local STEP, TOP = 5, 200

local function worth(exp, meso, price)
    return exp / (1 + price * math.max(-meso, 0))
end

local function earns(g)
    local yield = yielded(g.map)
    return worth(g.exp * yield, g.picks * yield - spent(g), memory.meso_time) * g.left
end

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

local function planned(s, list)
    local was = memory.meso_time
    local now = {}
    now[PRICES[1]] = outlook(s, list, s.level, PRICES[1])
    if #now[PRICES[1]] == 0 then
        memory.meso_time = was
        return nil, 0
    end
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

function grounds_lib.outdone(s, g)
    local rival = g.rival
    if rival == nil then
        return false
    end
    return earns(g) / (s.map == g.map and g.left or 1) < earns(rival)
end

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
                f.rate, f.pace, f.targets, f.hp_use, f.mp_use, f.ammo, f.picks, _, f.blow_time =
                    forecast(g.map, g.hp_time, g.mp_time, g.death_time, g.hp_gain, g.mp_gain, attack)
                local potions = f.hp_use * g.hp_per + f.mp_use * g.mp_per + price / seconds
                local exp = f.rate > 0 and 1 / (1 / f.rate - potions * mt / f.pace) or 0
                if exp > top then
                    top = exp
                    g.boost = { id = id, attack = attack, seconds = seconds, price = price }
                    g.exp, g.raw, g.pace, g.picks, g.targets, g.hp_use, g.mp_use = exp, f.rate, f.pace, f.picks,
                        f.targets, f.hp_use, f.mp_use
                    g.blow_time = f.blow_time
                    g.potions, g.ammo = potions, f.ammo
                end
            end
        end
    end
end

function grounds_lib.choose(s)
    local best, price
    if GROUND ~= 0 and MESO_TIME > 0 then
        memory.meso_time, price = MESO_TIME, MESO_TIME
    else
        best, price = planned(s, free(s, s.level))
    end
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

function grounds_lib.find(s, map)
    local g = at(s, map)
    if g ~= nil then
        forecast_ground(s, g)
        g.needs = travel.needs(s, g, g.town)
    end
    return g
end

return grounds_lib
