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
    errand = nil, -- { town, tried, trades, sold, over } of the town the bot is in
}

local order_seq = 0

local function trade_key(act)
    return act.kind .. ":" .. (act.npc or 0) .. ":" .. (act.item or 0)
end

-- The cheapest set of stars, bullets or arrows among `items` (id -> price) that the bot would fire, or nil: one as
-- strong as the best it holds. The client fires from the first slot that holds enough, so a weaker set goes out in
-- place of a better one behind it: a Night Lord with 2000 Ilbis at hand threw the plain stars it bought beside them
-- (docs/bot-history.ko.md 2026-12-21). Arrows went by whichever the shop listed first.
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

-- Whether a shop of town sells the bot more of what it fires: else it takes out only what its slots recharge to.
local function sells_ammo(s, town)
    if s.ammo == nil then
        return false
    elseif not s.ammo.recharges then
        return true
    end
    for _, sh in ipairs(shops(town)) do
        if set_among(s, sh.items) ~= nil then
            return true
        end
    end
    return false
end

-- The seconds of hunting at `needs` whose potions and projectiles the use tab holds together, one slot kept for what
-- the bot picks up: the slots they take now and the free ones, over the slots a second of each takes. Projectiles the
-- town sells no more of (sells_ammo) take the slots they have, however long the trip. A Night Lord that
-- took out the stars of a trip as long as its money lasted filled the tab with 22 stacks, could buy no MP potion and
-- went back and forth to town (docs/bot-history.ko.md 2026-12-16).
local function fits(s, needs, map, town)
    local free, per = s.free_use - 1, 0
    for _, n in pairs(needs) do
        local capacity = math.max(item(n.pot.id).capacity, 1)
        free = free + math.ceil(bag.count(s, n.pot.id) / capacity)
        per = per + n.rate / n.pot.gain / capacity
    end
    if s.ammo ~= nil and s.ammo.stack > 0 and sells_ammo(s, town) then
        free = free + math.ceil(s.projectiles / s.ammo.stack)
        per = per + (memory.use_rate(map, "projectiles") or 0) / s.ammo.stack
    end
    return per > 0 and math.max(free, 0) / per or math.huge
end

-- What the bot should buy in a town before it goes out, as {item, count} by priority, what the town sells, whether its
-- meso, all but what it keeps for its ways (bag.kept), falls short of it, the potions it has no use for on that trip
-- (bag.surplus), and the projectiles it takes out (memory.shots).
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
    -- Food for the pet for a day of hunting (bag.FOOD): what its hunger takes in it, less what the food it carries
    -- gives (bag.food); in the food of this town that gives a point for least. It comes before the potions, which take
    -- what is left of the budget: a day of it costs little, and few towns sell it. A town that sells none keeps back
    -- what the cheapest food costs in the towns that do (price), for the trip there (node.feed).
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
    -- Potions for as long a trip out as what the bot has lasts (bag.lasts) and the use tab holds (fits), bag.FULL at
    -- most: HP and MP for the same seconds, on top of the drinks of each it keeps to get back to town (bag.RESERVE);
    -- each in the potion the ground buys (travel.needs), of which only the potions the hunt drinks count (bag.stock).
    local g = hunt.ground
    local there, needs = travel.there(s, g), travel.needs(s, g, town)
    local seconds = math.min(bag.lasts(there, needs), bag.FULL, fits(s, needs, g.map, town))
    short = short or seconds < bag.STOCK
    -- What a shop sells only so many of a day goes first (bag.rations), here or in the town the bot goes to for it next
    -- (travel.ration), and the potion makes up the rest: bought first, the potion took the meso the trip was for.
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
    for _, stat in ipairs({ "hp", "mp" }) do
        local n = needs[stat]
        if n ~= nil then
            local lacks = n.rate * seconds - bag.stock(there, n, stat).spare - (rationed[stat] or 0)
            if lacks > 0 then
                local count = math.ceil(lacks / n.pot.gain)
                log(string.format("%s potion %d fills %d for %d meso, %.1f a second for %ds: buys %d", stat, n.pot.id,
                    n.pot.gain, n.pot.price, n.rate, seconds, count))
                want(n.pot.id, count, n.pot.price)
            end
        end
    end
    local surplus = bag.surplus(there, needs, seconds)
    local shots = memory.shots(g.map, seconds)
    if s.ammo ~= nil and not s.ammo.recharges and s.projectiles < shots then
        local prices = {}
        for id, entry in pairs(sold) do
            prices[id] = entry.price
        end
        local id = set_among(s, prices)
        if id ~= nil then
            want(id, shots - s.projectiles, prices[id])
        end
    end
    -- The attack potion the ground is hunted with (grounds.lua keep_boost): one for each span of its buff in the trip.
    local b = g.boost
    if b ~= nil and sold[b.id] ~= nil then
        local count = math.ceil(seconds / b.seconds) - bag.count(s, b.id)
        log(string.format("boost potion %d adds %d attack for %ds at %d meso: buys %d", b.id, b.attack, b.seconds,
            sold[b.id].price, count))
        want(b.id, count, sold[b.id].price)
    end
    return wants, sold, short, surplus, shots
end

-- The plan of what the bot should do in town now: sell its loot and the potions it has no use for, once a visit, when
-- its bags fill or its meso does not pay for a whole stock, buy what is short, recharge stars and bullets. Each trade is
-- numbered, so the errand knows which trade an order of the plan ran.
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
    for _, w in ipairs(wants) do
        local entry = sold[w.item]
        trade(entry.map, { kind = "buy", npc = entry.npc, item = w.item, count = w.count }, "buy")
    end
    if s.ammo ~= nil and s.ammo.recharges and s.projectiles < shots then
        -- A shop recharges the stars or bullets it lists, and only slots short of full; with no slot to recharge, a
        -- shop sells a new set as good as the bot's best (set_among). The nearest shop that does what it needs is used.
        local near, near_steps, near_act = nil, nil, nil
        for _, sh in ipairs(shops(town)) do
            local act = { kind = "buy", npc = sh.npc }
            local can = false
            for id in pairs(s.recharges) do
                can = can or sh.items[id] ~= nil
            end
            if next(s.recharges) == nil then
                act.item, act.count = set_among(s, sh.items), 1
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
        upkeep.errand = { town = town, tried = {}, trades = {} }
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
