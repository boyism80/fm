local skills = require("lib.skills")

local bag = {}

bag.NEAREST_TOWN_SCROLL = 2030000

local DANGER_ROOM = 0.05

bag.SPEND = 0.8

bag.STOCK = 1800
bag.FULL = 3600

bag.FOOD = 86400

bag.RESERVE = 2

-- The least the bot hunts on with of what its weapon fires, and of free etc and equipment slots: below either it goes
-- back to town (needs_town), and its hunt stops (limits).
local SHOTS, SLOTS = 50, 2

function bag.band(s, stat, danger)
    local band = { low = 0.5, high = 1 }
    local max = s.max_hp
    if stat == "mp" then
        band = { low = 0.3, high = 1 }
        max = s.max_mp
        danger = (danger or s.danger_mp) + s.dearest_mp
    else
        local berserk = s.skills[skills.BERSERK] ~= nil and skill(skills.BERSERK) or nil
        if berserk ~= nil and berserk.x > 0 then
            band = { low = berserk.x / 200, high = berserk.x / 100 }
        end
        danger = danger or s.danger
    end
    local line = math.min((danger or 0) / math.max(max, 1) + DANGER_ROOM, 1)
    if line > band.low then
        band.low = line
        band.high = math.max(band.high, math.min(1, line + 0.2))
    end
    return band
end

function bag.missing(s, stat)
    local band = bag.band(s, stat)
    if stat == "hp" then
        return s.max_hp * (band.high - band.low) + math.min(s.danger, s.max_hp * band.low) / 2
    end
    return s.max_mp * (band.high - band.low) + math.min(s.danger_mp, s.max_mp * band.low) / 2
end

function bag.gain(s, it, stat, missing)
    local max = stat == "hp" and s.max_hp or s.max_mp
    local gain = it[stat] + it[stat .. "_rate"] * max / 100
    return math.min(gain, missing or bag.missing(s, stat))
end

function bag.count(s, id)
    return s.items[id] or 0
end

function bag.potions(s, stat, missing)
    local list = {}
    local hp_point, mp_point = point_prices()
    for id, n in pairs(s.items) do
        local it = item(id)
        if it ~= nil and n > 0 and it.move_to <= 0 then
            local gain = bag.gain(s, it, stat, missing)
            if gain > 0 then
                local cost = price(id) or bag.gain(s, it, "hp") * hp_point + bag.gain(s, it, "mp") * mp_point
                list[#list + 1] = { id = id, gain = gain, n = n, price = cost, sale = it.price, per = cost / gain }
            end
        end
    end
    return list
end

function bag.sold(s, town, stat)
    local list = {}
    for _, sh in ipairs(shops(town)) do
        for id, price in pairs(sh.items) do
            local it = price > 0 and item(id) or nil
            if it ~= nil and it.move_to <= 0 and (sh.left == nil or sh.left[id] == nil) then
                local gain = bag.gain(s, it, stat)
                if gain > 0 then
                    list[#list + 1] = { id = id, gain = gain, price = price, per = price / gain }
                end
            end
        end
    end
    return list
end

function bag.wealth(s)
    local worth, counted = s.meso + s.loot, {}
    for _, stat in ipairs({ "hp", "mp" }) do
        for _, p in ipairs(bag.potions(s, stat)) do
            if not counted[p.id] then
                counted[p.id] = true
                worth = worth + p.n * p.price
            end
        end
    end
    return worth
end

function bag.food(s)
    local total = 0
    for id, fill in pairs(s.pet ~= nil and s.pet.foods or {}) do
        total = total + fill * bag.count(s, id)
    end
    return total
end

function bag.outlay(s)
    return bag.SPEND * bag.wealth(s)
end

function bag.kept(s)
    return (1 - bag.SPEND) * bag.wealth(s)
end

function bag.held(s, stat)
    local total = 0
    for _, p in ipairs(bag.potions(s, stat)) do
        total = total + p.n * p.gain
    end
    return total
end

function bag.drinks(s, stat)
    return bag.held(s, stat) / bag.missing(s, stat)
end

function bag.drunk(s, n, stat)
    local drunk = {}
    for _, id in ipairs(n.drinks or {}) do
        drunk[id] = true
    end
    if next(drunk) == nil then
        return drunk, true
    end
    for _, p in ipairs(bag.potions(s, stat)) do
        if n.pot ~= nil and p.gain >= n.pot.gain and p.per < n.pot.per then
            drunk[p.id] = true
        end
    end
    return drunk, false
end

function bag.rations(s, town, needs)
    local list, taken = {}, {}
    for _, sh in ipairs(shops(town)) do
        for id, left in pairs(sh.left or {}) do
            local it, price = item(id), sh.items[id]
            for _, stat in ipairs({ "hp", "mp" }) do
                local n = needs[stat]
                local gain = n ~= nil and it ~= nil and bag.gain(s, it, stat) or 0
                if not taken[id] and left > 0 and gain > 0 and gain >= n.pot.gain and price / gain < n.pot.per then
                    taken[id] = true
                    local count = math.min(left, math.floor(math.max(s.meso - bag.kept(s), 0) / price))
                    if count > 0 then
                        list[#list + 1] = {
                            id = id,
                            stat = stat,
                            gain = gain,
                            price = price,
                            count = count,
                            npc = sh.npc,
                            map = sh.map,
                            saved = count * (gain * n.pot.per - price)
                        }
                    end
                end
            end
        end
    end
    return list
end

function bag.stock(s, n, stat)
    local drunk, all = bag.drunk(s, n, stat)
    local stock = { spare = 0, sale = 0, drinks = {}, goods = {}, extra = 0 }
    local reserve = bag.RESERVE * bag.missing(s, stat)
    for _, p in ipairs(bag.potions(s, stat)) do
        if all or drunk[p.id] then
            stock.spare, stock.sale = stock.spare + p.n * p.gain, stock.sale + p.n * p.sale
            stock.drinks[#stock.drinks + 1] = p
        else
            stock.goods[#stock.goods + 1] = p
        end
    end
    table.sort(stock.goods, function(p, q) return p.sale / p.gain < q.sale / q.gain end)
    for _, p in ipairs(stock.goods) do
        local kept = math.min(math.ceil(reserve / p.gain), p.n)
        reserve = reserve - kept * p.gain
        p.extra = p.n - kept
        stock.extra = stock.extra + p.extra * p.sale
    end
    stock.spare = stock.spare - math.max(reserve, 0)
    return stock
end

function bag.lasts(s, needs, owes)
    local meso = s.meso + s.loot - bag.kept(s) - (owes or 0)
    local burn, ends = 0, {}
    for stat, n in pairs(needs) do
        local stock = bag.stock(s, n, stat)
        local spare = stock.spare
        meso = meso + stock.extra
        if spare <= 0 then
            meso = meso + spare * n.pot.per
            burn = burn + n.rate * n.pot.per
        else
            local per = stock.sale / spare
            meso = meso + spare * per
            burn = burn + n.rate * per
            if n.rate > 0 then
                ends[#ends + 1] = { at = spare / n.rate, more = n.rate * (n.pot.per - per) }
            end
        end
    end
    if meso < 0 then
        return 0
    end
    table.sort(ends, function(p, q) return p.at < q.at end)
    local seconds = 0
    for _, e in ipairs(ends) do
        local cost = burn * (e.at - seconds)
        if meso < cost then
            break
        end
        meso, seconds, burn = meso - cost, e.at, burn + e.more
    end
    return burn > 0 and seconds + meso / burn or math.huge
end

function bag.surplus(s, needs, seconds)
    local extra, drunk = {}, {}
    for stat, n in pairs(needs) do
        for id in pairs(bag.drunk(s, n, stat)) do
            drunk[id] = true
        end
    end
    for stat, n in pairs(needs) do
        local stock = bag.stock(s, n, stat)
        for _, p in ipairs(stock.goods) do
            if p.sale > 0 and p.extra > 0 and not drunk[p.id] then
                extra[p.id] = p.extra
            end
        end
        local left = stock.spare - n.rate * seconds
        local list = stock.drinks
        table.sort(list, function(p, q) return p.sale / p.gain > q.sale / q.gain end)
        for _, p in ipairs(list) do
            local count = p.sale > 0 and math.min(math.floor(left / p.gain), p.n) or 0
            if count > 0 then
                extra[p.id] = count
                left = left - count * p.gain
            end
        end
    end
    return extra
end

function bag.needs_projectiles(s)
    return s.ammo ~= nil and not s.soul_arrow
end

function bag.fires(s, id)
    return s.ammo ~= nil and math.floor(id / s.ammo.of) == s.ammo.kind
end

function bag.lines(s)
    return {
        hp = bag.band(s, "hp").low,
        hp_floor = bag.band(s, "hp", 0).low,
        hp_room = DANGER_ROOM * s.max_hp,
        mp = bag.drinks(s, "mp") > 0 and bag.band(s, "mp").low or nil,
    }
end

function bag.limits(s)
    return {
        projectiles = bag.needs_projectiles(s) and SHOTS or nil,
        free_slots = SLOTS,
    }
end

function bag.needs_town(s, affords)
    for _, stat in ipairs({ "hp", "mp" }) do
        if bag.drinks(s, stat) < bag.RESERVE and affords(s, stat) then
            local max = stat == "hp" and s.max_hp or s.max_mp
            if bag.drinks(s, stat) == 0 and s[stat] < max * bag.band(s, stat).low then
                return "no_" .. stat .. "_potion"
            end
            return stat .. "_potions"
        end
    end
    if bag.needs_projectiles(s) and s.projectiles < SHOTS then
        return "projectiles"
    end
    if s.free_etc < SLOTS or s.free_equip < SLOTS or s.free_use < 1 then
        return "full"
    end
    return nil
end

return bag
