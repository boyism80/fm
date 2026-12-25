local bag = require("lib.bag")
local memory = require("lib.memory")
local travel = require("lib.travel")
local hunt = require("node.hunt")

local SELL_AT = 8

local upkeep = {
    name = "upkeep",
    errand = nil,
}

local order_seq = 0

local function trade_key(act)
    return act.kind .. ":" .. (act.npc or 0) .. ":" .. (act.item or 0)
end

local function set_among(s, items)
    local best = nil
    for id, price in pairs(items) do
        if bag.fires(s, id) and price > 0 and item(id).attack >= s.ammo.attack
            and (best == nil or price < items[best] or price == items[best] and id < best) then
            best = id
        end
    end
    return best
end

local function slots_of(s, goods)
    local slots = 0
    for _, w in ipairs(goods) do
        local capacity = math.max(item(w.item).capacity, 1)
        if s.ammo ~= nil and s.ammo.recharges and bag.fires(s, w.item) then
            slots = slots + w.count
        else
            local held = bag.count(s, w.item)
            slots = slots + math.ceil((held + w.count) / capacity) - math.ceil(held / capacity)
        end
    end
    return slots
end

local function fits(s, goods_for, free, most)
    if slots_of(s, goods_for(most)) <= free then
        return most
    end
    local low, high = 0, most
    while high - low > 1 do
        local mid = (low + high) / 2
        if slots_of(s, goods_for(mid)) <= free then
            low = mid
        else
            high = mid
        end
    end
    return low
end

local function shopping(s, town)
    local wants = {}
    local budget, short = math.max(s.meso - bag.kept(s), 0), false
    local function want(id, n, price)
        if n <= 0 or price <= 0 then
            return
        end
        short = short or n * price > budget
        n = math.min(n, math.floor(budget / price))
        if n > 0 then
            wants[#wants + 1] = { item = id, count = n }
            budget = budget - n * price
        end
    end
    local sold = {}
    for _, sh in ipairs(shops(town)) do
        for id, price in pairs(sh.items) do
            if price > 0 then
                sold[id] = { npc = sh.npc, map = sh.map, price = price }
            end
        end
    end
    local scroll = bag.NEAREST_TOWN_SCROLL
    if bag.count(s, scroll) < 2 and sold[scroll] ~= nil then
        want(scroll, 2 - bag.count(s, scroll), sold[scroll].price)
    end
    if s.pet ~= nil then
        local lacks = s.pet.hunger * bag.FOOD - bag.food(s)
        local here, anywhere = nil, nil
        for id, fill in pairs(s.pet.foods) do
            local food = { id = id, fill = fill, price = price(id) }
            food.per = food.price / fill
            if anywhere == nil or food.per < anywhere.per or food.per == anywhere.per and id < anywhere.id then
                anywhere = food
            end
            local entry = sold[id]
            if entry ~= nil and (here == nil or entry.price / fill < here.per
                    or entry.price / fill == here.per and id < here.id) then
                here = { id = id, fill = fill, price = entry.price, per = entry.price / fill }
            end
        end
        if lacks > 0 and here ~= nil then
            want(here.id, math.ceil(lacks / here.fill), here.price)
        elseif lacks > 0 and anywhere ~= nil then
            budget = math.max(budget - math.ceil(lacks / anywhere.fill) * anywhere.price, 0)
        end
    end
    local g = hunt.ground
    local there, needs = travel.there(s, g), travel.needs(s, g, town)
    local rationed = {}
    local _, ahead = travel.ration(s, g)
    for _, r in ipairs(ahead or {}) do
        rationed[r.stat] = (rationed[r.stat] or 0) + r.count * r.gain
        budget = math.max(budget - r.count * r.price, 0)
    end
    for _, r in ipairs(bag.rations(there, town, needs)) do
        log(string.format("%s potion %d fills %d for %d meso: buys the %d left today", r.stat, r.id, r.gain, r.price,
            r.count))
        want(r.id, r.count, r.price)
        rationed[r.stat] = (rationed[r.stat] or 0) + r.count * r.gain
    end
    local prices = {}
    for id, entry in pairs(sold) do
        prices[id] = entry.price
    end
    local ammo = s.ammo ~= nil and set_among(s, prices) or nil
    local spare = {}
    for stat, n in pairs(needs) do
        spare[stat] = bag.stock(there, n, stat).spare + (rationed[stat] or 0)
    end
    local function goods_for(seconds)
        local goods = {}
        local function lacks(id, n)
            if n > 0 then
                goods[#goods + 1] = { item = id, count = math.ceil(n) }
            end
        end
        for _, stat in ipairs({ "hp", "mp" }) do
            local n = needs[stat]
            if n ~= nil then
                lacks(n.pot.id, (n.rate * seconds - spare[stat]) / n.pot.gain)
            end
        end
        if ammo ~= nil then
            local short_of = memory.shots(g.map, seconds) - s.projectiles
            if s.ammo.recharges then
                for id, room in pairs(s.recharges) do
                    short_of = short_of - (sold[id] ~= nil and room or 0)
                end
                short_of = short_of / math.max(item(ammo).capacity, s.ammo.stack, 1)
            end
            lacks(ammo, short_of)
        end
        if g.boost ~= nil and sold[g.boost.id] ~= nil then
            lacks(g.boost.id, math.ceil(seconds / g.boost.seconds) - bag.count(s, g.boost.id))
        end
        return goods
    end
    local seconds = fits(s, goods_for, s.free_use - 1 - slots_of(s, wants), math.min(bag.lasts(there, needs), bag.FULL))
    short = short or seconds < bag.STOCK
    for _, w in ipairs(goods_for(seconds)) do
        log(string.format("buys %d of %d at %d meso for %ds", w.count, w.item, prices[w.item] or 0, seconds))
        want(w.item, w.count, prices[w.item] or 0)
    end
    local surplus = bag.surplus(there, needs, seconds)
    local shots = memory.shots(g.map, seconds)
    return wants, sold, short, surplus, shots
end

local function plan_errands(s, errand)
    local town, tried = errand.town, errand.tried
    local trades = {}
    local function trade(map, act, why)
        if not tried[trade_key(act)] and not blocked(act) then
            trades[#trades + 1] = { map = map, act = act, why = why }
            return true
        end
        return false
    end
    local wants, sold, short, surplus, shots = shopping(s, town)
    local full = s.free_etc < SELL_AT or s.free_equip < SELL_AT or s.free_use < SELL_AT
    for _, shop in ipairs(shops(town)) do
        if not errand.sold and (full or short and (s.loot > 0 or next(surplus) ~= nil))
            and trade(shop.map, { kind = "sell", npc = shop.npc, surplus = surplus }, "sell") then
            break
        end
    end
    if #trades == 0 then
        local can_fill = {}
        for id in pairs(s.recharges) do
            can_fill[id] = true
        end
        for _, w in ipairs(wants) do
            local entry = sold[w.item]
            trade(entry.map, { kind = "buy", npc = entry.npc, item = w.item, count = w.count }, "buy")
            if bag.fires(s, w.item) and s.ammo.recharges and item(w.item).capacity < s.ammo.stack then
                can_fill[w.item] = true
            end
        end
        if s.ammo ~= nil and s.ammo.recharges and s.projectiles < shots then
            local near, near_steps, near_act = nil, nil, nil
            for _, sh in ipairs(shops(town)) do
                local act = { kind = "buy", npc = sh.npc }
                local can = false
                for id in pairs(can_fill) do
                    can = can or sh.items[id] ~= nil
                end
                local _, steps = route(s.map, sh.map)
                if can and steps ~= nil and not tried[trade_key(act)] and not blocked(act)
                    and (near_steps == nil or steps < near_steps) then
                    near, near_steps, near_act = sh, steps, act
                end
            end
            if near ~= nil then
                trade(near.map, near_act, "recharge")
            end
        end
    end

    local plan, walks = {}, {}
    for _, t in ipairs(trades) do
        if walks[t.map] == nil then
            plan[#plan + 1] = { kind = "go", map = t.map, why = "supply." .. t.why, via = "supply." .. t.why }
            walks[t.map] = #plan
            for _, u in ipairs(trades) do
                if u.map == t.map then
                    order_seq = order_seq + 1
                    errand.trades[order_seq] = trade_key(u.act)
                    local act = { order = order_seq, needs = { walks[t.map] }, via = "supply." .. u.why }
                    for k, v in pairs(u.act) do
                        act[k] = v
                    end
                    plan[#plan + 1] = act
                end
            end
        end
    end
    return plan
end

upkeep.when = function(s)
    local errand = upkeep.errand
    return town_of(s.map) ~= nil and (errand == nil or not errand.over)
end

upkeep.act = function(s)
    local town = town_of(s.map)
    if upkeep.errand == nil or upkeep.errand.town ~= town then
        upkeep.errand = { town = town, tried = {}, trades = {} }
    end
    local plan = plan_errands(s, upkeep.errand)
    if #plan == 0 then
        upkeep.errand.over = true
        return nil
    end
    return plan
end

function upkeep.observe(s)
    local errand = upkeep.errand
    if errand == nil then
        return
    end
    if errand.town ~= town_of(s.map) then
        upkeep.errand = nil
        return
    end
    for _, o in ipairs(s.plan) do
        local key = errand.trades[o.order]
        if key ~= nil and (o.state == "done" or o.state == "failed" or o.state == "skipped") then
            errand.tried[key] = true
            errand.sold = errand.sold or o.state == "done" and key:find("^sell:") ~= nil
        end
    end
end

return upkeep
