-- The errands of the town the bot is in. Town errands are lists of orders, as fb's crew orders: a walk to each shop and
-- the trades there, each needing that walk. An order runs only when the orders it needs are done; one that fails or
-- is skipped skips the orders that need it, and is not planned again in the same visit. A list that ends is planned
-- once more for what is still short, and the visit's errands are over when that plan is empty.

local bag = require("lib.bag")
local memory = require("lib.memory")
local travel = require("lib.travel")

local SELL_AT = 8 -- free etc or equipment slots below this sell the loot in town

local upkeep = {
    name = "upkeep",
    errand = nil, -- { town, orders, tried, over } of the town the bot is in
}

local order_seq = 0

local function trade_key(act)
    return act.kind .. ":" .. (act.npc or 0) .. ":" .. (act.item or 0)
end

-- What the bot should buy in a town before it goes out, as {item, count} by priority.
local function shopping(s, town)
    local supply = memory.supply
    local wants = {}
    local budget = s.meso * 0.6
    local function want(id, n, price)
        if n <= 0 or price <= 0 then
            return
        end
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
    for _, stat in ipairs({ "hp", "mp" }) do
        local have = bag.potion_count(s, stat)
        if have < supply[stat] then
            -- The potion that restores the most in all for the money left, so carrying more never leaves the bot
            -- buying nothing.
            local best, best_total = nil, 0
            for id, entry in pairs(sold) do
                local it = item(id)
                if it ~= nil and it.move_to <= 0 then
                    local other = stat == "hp" and it.mp or it.hp
                    local total = it[stat] * math.min(supply[stat] - have, math.floor(budget / entry.price))
                    if other == 0 and total > best_total then
                        best, best_total = id, total
                    end
                end
            end
            if best ~= nil then
                want(best, supply[stat] - have, sold[best].price)
            end
        end
    end
    if s.ranged and s.weapon_type ~= 47 and s.projectiles < supply.projectiles then
        for id, entry in pairs(sold) do
            if bag.shoots(s, id) then
                want(id, supply.projectiles - s.projectiles, entry.price)
                break
            end
        end
    end
    return wants, sold
end

-- The orders of what the bot should do in town now: sell when the bags fill, buy what is short, recharge stars.
local function plan_errands(s, town, tried)
    local trades = {}
    local function trade(map, act, why)
        if not tried[trade_key(act)] and not blocked(act) then
            trades[#trades + 1] = { map = map, act = act, why = why }
            return true
        end
        return false
    end
    if s.free_etc < SELL_AT or s.free_equip < SELL_AT then
        for _, shop in ipairs(shops(town)) do
            if trade(shop.map, { kind = "sell", npc = shop.npc }, "sell") then
                break
            end
        end
    end
    local wants, sold = shopping(s, town)
    for _, w in ipairs(wants) do
        local entry = sold[w.item]
        trade(entry.map, { kind = "buy", npc = entry.npc, item = w.item, count = w.count }, "buy")
    end
    if s.weapon_type == 47 and s.projectiles < memory.supply.projectiles then
        -- A shop recharges the stars it lists, and only slots short of full; with no slot to recharge, a shop that
        -- prices a star sells a new set of it. The nearest shop that does what the bot needs is used.
        local near, near_steps, near_act = nil, nil, nil
        for _, sh in ipairs(shops(town)) do
            local act = { kind = "buy", npc = sh.npc }
            local can = false
            for id in pairs(s.recharges) do
                can = can or sh.items[id] ~= nil
            end
            if next(s.recharges) == nil then
                for id, price in pairs(sh.items) do
                    if math.floor(id / 10000) == 207 and price > 0 and (act.item == nil or price < sh.items[act.item]) then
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
    local orders, walks = {}, {}
    local function add(o)
        order_seq = order_seq + 1
        o.id, o.state = order_seq, "pending"
        orders[#orders + 1] = o
        return o.id
    end
    for _, t in ipairs(trades) do
        if walks[t.map] == nil then
            walks[t.map] = add({ walk = t.map, why = t.why })
            for _, u in ipairs(trades) do
                if u.map == t.map then
                    add({ act = u.act, at = u.map, needs = { walks[t.map] }, why = u.why })
                end
            end
        end
    end
    return orders
end

-- The next action of the errand list, or nil when every order is over. A trade the bot comes back to from elsewhere
-- walks to its shop again; trades done stay done.
local function run_errands(s)
    local errand = upkeep.errand
    local by_id = {}
    for _, o in ipairs(errand.orders) do
        by_id[o.id] = o
    end
    for _, o in ipairs(errand.orders) do
        if o.state == "pending" then
            for _, n in ipairs(o.needs or {}) do
                local need = by_id[n].state
                if need == "failed" or need == "skipped" then
                    o.state = "skipped"
                    errand.tried[trade_key(o.act)] = true
                end
            end
        end
        if o.state == "pending" and o.walk ~= nil then
            if s.map == o.walk then
                o.state = "done"
            else
                local act, via = travel.go(s, o.walk, "supply." .. o.why)
                if via ~= "supply." .. o.why .. ".stuck" then
                    return act, via
                end
                o.state = "failed"
            end
        elseif o.state == "pending" then
            if s.map ~= o.at then
                by_id[o.needs[1]].state = "pending"
                return run_errands(s)
            end
            local act = { order = o.id }
            for k, v in pairs(o.act) do
                act[k] = v
            end
            return act, "supply." .. o.why
        end
    end
    return nil
end

upkeep.when = function(s)
    local errand = upkeep.errand
    return town_of(s.map) ~= nil and (errand == nil or not errand.over)
end

-- The errand list of this visit, planned as the bot comes in; nil once every order is over.
upkeep.act = function(s)
    local town = town_of(s.map)
    if upkeep.errand == nil or upkeep.errand.town ~= town then
        upkeep.errand = { town = town, tried = {}, orders = plan_errands(s, town, {}) }
    end
    local errand = upkeep.errand
    while not errand.over do
        local act, via = run_errands(s)
        if act ~= nil then
            return act, via
        end
        errand.orders = plan_errands(s, town, errand.tried)
        errand.over = #errand.orders == 0
    end
    return nil
end

-- An order's result comes back with its number on the action that ran it; leaving a town ends its errands.
function upkeep.observe(s)
    local errand = upkeep.errand
    local last = s.last
    if errand ~= nil and last ~= nil and last.order ~= 0 then
        for _, o in ipairs(errand.orders) do
            if o.id == last.order and o.state == "pending" then
                o.state = last.ok and "done" or "failed"
                if not last.ok then
                    errand.tried[trade_key(o.act)] = true
                end
            end
        end
    end
    if errand ~= nil and errand.town ~= town_of(s.map) then
        upkeep.errand = nil
    end
end

return upkeep
