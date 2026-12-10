-- The errands of the town the bot is in. Town errands are a plan of orders, as fb's crew orders: a walk to each
-- shop and the trades there, each needing that walk; Go runs them (`orders`). A trade that fails or is skipped is not
-- planned again in the same visit. A plan that runs out is planned once more for what is still short, and the
-- visit's errands are over when that plan is empty.

local bag = require("lib.bag")
local memory = require("lib.memory")
local travel = require("lib.travel")
local hunt = require("node.hunt")

local SELL_AT = 8 -- free use, etc or equipment slots below this sell the loot in town

local upkeep = {
    name = "upkeep",
    errand = nil, -- { town, keep, tried, trades, sold, over } of the town the bot is in
}

local order_seq = 0

local function trade_key(act)
    return act.kind .. ":" .. (act.npc or 0) .. ":" .. (act.item or 0)
end

-- What the bot should buy in a town before it goes out, as {item, count} by priority, what the town sells, and whether
-- its meso, all but the `keep` it holds back for its ways, falls short of it.
local function shopping(s, town, keep)
    local supply = memory.supply
    local wants = {}
    local budget, short = math.max(s.meso - keep, 0), false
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
    -- Potions for as long a trip out as the bot's meso buys (bag.outlay), bag.FULL at most: HP and MP for the same
    -- seconds, at the rates its trips out on the ground spent them or else at the forecast's, on top of the drinks of
    -- each it keeps to get back to town (bag.RESERVE); each in the potion of this town whose point costs least
    -- (travel.drink).
    local g = hunt.ground
    local way = travel.supply_way(s, g)
    local need, reserve, spend = {}, 0, 0
    for _, stat in ipairs({ "hp", "mp" }) do
        local pot = travel.drink(s, g, town, stat, way)
        if pot ~= nil then
            local rate = memory.use_rate(g.map, stat) or g[stat .. "_use"]
            need[stat] = { pot = pot, rate = rate }
            reserve = reserve + bag.RESERVE * bag.missing(s, stat) * pot.per
            spend = spend + rate * pot.per
        end
    end
    local seconds = 0
    if spend > 0 then
        local pays = bag.outlay(s) - reserve
        seconds = math.min(math.max(pays, 0) / spend, bag.FULL)
        short = short or pays < spend * bag.STOCK
    end
    for _, stat in ipairs({ "hp", "mp" }) do
        local n = need[stat]
        if n ~= nil then
            local lacks = n.rate * seconds + bag.RESERVE * bag.missing(s, stat) - bag.held(s, stat)
            if lacks > 0 then
                local count = math.ceil(lacks / n.pot.gain)
                log(string.format("%s potion %d fills %d for %d meso, %.1f a second for %ds: buys %d", stat, n.pot.id,
                    n.pot.gain, n.pot.price, n.rate, seconds, count))
                want(n.pot.id, count, n.pot.price)
            end
        end
    end
    if s.ranged and bag.recharged(s) == nil and s.projectiles < supply.projectiles then
        for id, entry in pairs(sold) do
            if bag.shoots(s, id) then
                want(id, supply.projectiles - s.projectiles, entry.price)
                break
            end
        end
    end
    return wants, sold, short
end

-- The plan of what the bot should do in town now: sell its loot, once a visit, when its bags fill or its meso does not
-- pay for a whole stock, buy what is short, recharge stars and bullets. Each trade is numbered, so the errand knows
-- which trade an order of the plan ran.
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
    local wants, sold, short = shopping(s, town, errand.keep)
    local full = s.free_etc < SELL_AT or s.free_equip < SELL_AT or s.free_use < SELL_AT
    for _, shop in ipairs(shops(town)) do
        if not errand.sold and (full or short and s.loot > 0) and trade(shop.map, { kind = "sell", npc = shop.npc }, "sell") then
            break
        end
    end
    for _, w in ipairs(wants) do
        local entry = sold[w.item]
        trade(entry.map, { kind = "buy", npc = entry.npc, item = w.item, count = w.count }, "buy")
    end
    local family = bag.recharged(s)
    if family ~= nil and s.projectiles < memory.supply.projectiles then
        -- A shop recharges the stars or bullets it lists, and only slots short of full; with no slot to recharge, a
        -- shop that prices one sells a new set of it. The nearest shop that does what the bot needs is used.
        local near, near_steps, near_act = nil, nil, nil
        for _, sh in ipairs(shops(town)) do
            local act = { kind = "buy", npc = sh.npc }
            local can = false
            for id in pairs(s.recharges) do
                can = can or sh.items[id] ~= nil
            end
            if next(s.recharges) == nil then
                for id, price in pairs(sh.items) do
                    if math.floor(id / 10000) == family and price > 0 and (act.item == nil or price < sh.items[act.item]) then
                        act.item, act.count = id, 1
                    end
                end
                can = act.item ~= nil
            end
            local _, steps = route(s.map, sh.map)
            if can and steps ~= nil and not tried[trade_key(act)] and not blocked(act) and (near_steps == nil or steps < near_steps) then
                near, near_steps, near_act = sh, steps, act
            end
        end
        if near ~= nil then
            trade(near.map, near_act, "recharge")
        end
    end

    -- One walk to each shop, in the order its first trade comes, and the trades there after it.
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

-- The plan of this visit's errands, planned as the bot comes in and again each time a plan runs out; nil once a plan
-- comes out empty.
upkeep.act = function(s)
    local town = town_of(s.map)
    if upkeep.errand == nil or upkeep.errand.town ~= town then
        upkeep.errand = { town = town, keep = (1 - bag.SPEND) * (s.meso + s.loot), tried = {}, trades = {} }
    end
    local plan = plan_errands(s, upkeep.errand)
    if #plan == 0 then
        upkeep.errand.over = true
        return nil
    end
    return plan
end

-- A trade that failed, or was skipped as its walk failed, is not tried again this visit, and a sale that went through
-- is the visit's only one; leaving a town ends its errands.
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
        if key ~= nil and (o.state == "failed" or o.state == "skipped") then
            errand.tried[key] = true
        elseif key ~= nil and o.state == "done" and key:find("^sell:") then
            errand.sold = true
        end
    end
end

return upkeep
