-- What the bot carries: potions, scrolls and projectiles, and whether it runs short of them.

local skills = require("lib.skills")

local bag = {}

bag.NEAREST_TOWN_SCROLL = 2030000

-- The share of its HP the bot keeps above the hardest blow it may meet (`danger`), so that blow never finds it under.
local DANGER_ROOM = 0.05

-- The share of its wealth (bag.wealth) the bot puts into potions; the rest pays its ways (scrolls, taxis, tickets).
bag.SPEND = 0.8

-- The seconds of hunting the bot wants potions for as it leaves town, and the most it buys them for, as a player fills
-- up and hunts for long.
bag.STOCK = 1800
bag.FULL = 3600

-- The seconds of hunting the bot buys its pet food for: food costs little and few towns sell it, so a player stocks up
-- for a day, as the kit does.
bag.FOOD = 86400

-- The drinks of HP and of MP the bot keeps to get back to town on (needs_town).
bag.RESERVE = 2

-- The least the bot hunts on with of what its weapon fires, and of free etc and equipment slots: below either it goes
-- back to town (needs_town), and its hunt stops (limits).
local SHOTS, SLOTS = 50, 2

-- The band of its HP or MP the bot keeps to, as shares of the most: it drinks below low, and a drink fills it toward
-- high. Half its HP, or Berserk's: Berserk adds its damage only while HP is at most x percent, so a bot that has it
-- fights under that and drinks only back up to it; a third of its MP. In a map whose mobs' hardest blow takes more of
-- either (`s.danger` and `s.danger_mp`, Magic Guard's share, or `danger` of a ground weighed), the bot drinks
-- before that blow could kill it, and fills a fifth above that. Its MP keeps, above that share, the MP of its
-- dearest attack: under it the bot would cast a cheaper attack only for want of MP, and it drinks the MP it spends
-- either way.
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
    -- A blow that takes more than all it has leaves it at full: over that, no drink would end (a Night Lord 150 drank at
    -- full HP in town and never left it, docs/bot-history.ko.md 2026-12-20).
    local line = math.min((danger or 0) / math.max(max, 1) + DANGER_ROOM, 1)
    if line > band.low then
        band.low = line
        band.high = math.max(band.high, math.min(1, line + 0.2))
    end
    return band
end

-- What one drink fills of HP or MP: the band between the drink line and the top, and how far under the line the blow
-- that takes the bot past it leaves it, half of the blow on average.
function bag.missing(s, stat)
    local band = bag.band(s, stat)
    if stat == "hp" then
        return s.max_hp * (band.high - band.low) + math.min(s.danger, s.max_hp * band.low) / 2
    end
    return s.max_mp * (band.high - band.low) + math.min(s.danger_mp, s.max_mp * band.low) / 2
end

-- What drinking a potion `it` gives back of `stat` with `missing` of it missing, what a drink finds missing (bag.missing)
-- unless told.
function bag.gain(s, it, stat, missing)
    local max = stat == "hp" and s.max_hp or s.max_mp
    local gain = it[stat] + it[stat .. "_rate"] * max / 100
    return math.min(gain, missing or bag.missing(s, stat))
end

function bag.count(s, id)
    return s.items[id] or 0
end

-- Potions the bot carries for HP or MP (stat): what each fills with `missing` missing (bag.gain), how many, the price of
-- one, to buy and as a shop takes it (`sale`), and that price a point (`per`). One that fills both, as the Power Elixirs
-- a player carries, counts for each: the bot drinks it for whichever runs low. One no shop sells costs what the shops
-- ask for the HP and MP a drink of it fills (point_prices): taken at what a shop pays for it, an event's Power Elixir
-- cost nothing, and the mages that drank one at every blow looked to spend nothing (docs/bot-history.ko.md 2026-12-18).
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

-- The potions the shops of town sell for HP or MP (stat): what each fills of a drink, its price, and
-- that price a point (`per`). One that fills both counts at its whole price for each.
function bag.sold(s, town, stat)
    local list = {}
    for _, sh in ipairs(shops(town)) do
        for id, price in pairs(sh.items) do
            local it = price > 0 and item(id) or nil
            -- A good a shop sells only so many of a day (`left`) cannot keep up a hunt: the errands buy it besides
            -- (upkeep), and the hunt drinks it in place of its potion where it does better (bag.drunk).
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

-- The meso the bot has, with what a shop pays for its loot and what the potions it carries for HP and MP cost at the
-- shops, so buying, which turns the one into the other, leaves it where it was. A potion that fills both counts once.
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

-- The fullness the food the bot carries gives its pet (s.pet.foods); 0 without a pet.
function bag.food(s)
    local total = 0
    for id, fill in pairs(s.pet ~= nil and s.pet.foods or {}) do
        total = total + fill * bag.count(s, id)
    end
    return total
end

-- What of its wealth the bot puts into the potions of one trip out, and what it keeps for its ways.
function bag.outlay(s)
    return bag.SPEND * bag.wealth(s)
end

function bag.kept(s)
    return (1 - bag.SPEND) * bag.wealth(s)
end

-- What the potions the bot carries for HP or MP fill, a drink at a time.
function bag.held(s, stat)
    local total = 0
    for _, p in ipairs(bag.potions(s, stat)) do
        total = total + p.n * p.gain
    end
    return total
end

-- How many drinks the potions the bot carries for HP or MP make: each drink fills what it finds missing,
-- so a bot with more HP needs more of the same potion for one.
function bag.drinks(s, stat)
    return bag.held(s, stat) / bag.missing(s, stat)
end

-- The potions the hunt at `n` drinks for HP or MP (stat), by id, and whether it drinks any (none listed): those the
-- ground was weighed with (n.drinks), and any the bot carries that fill at least what the potion it buys (n.pot) fills
-- a drink for less a point, as the Elixirs a shop sells only so many of a day: how fast a drink fills is what set the
-- cost of the blows there, and such a potion fills no slower.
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

-- What the shops of town sell only so many of a day (shop.left) that the hunt at `needs` would drink in place of its
-- potion (bag.drunk): each good once, for the first stat it fills as a drink of the potion does for less a point, all
-- that is left of it today that the bot's meso pays for (the sale takes as many talks as it needs), with the meso that
-- saves on the potion (`saved`). A hunt drinks far more than a day's sale and the good keeps, so the bot takes all of
-- it whatever it carries: bought for the seconds of one trip out, the errands of El Nath took one Elixir after the
-- trip there was weighed by the day's 150 (docs/bot-history.ko.md 2026-12-17).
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

-- What the potions the bot carries for HP or MP (stat) are to the hunt at `n`: the drinks it keeps to get back to town
-- (bag.RESERVE) any of them fill, those it fills least a point first, and past those the hunt counts only the potions
-- it drinks (n.drinks) as its stock (`drinks`: `spare` points, what they fetch at a shop, `sale`), as how fast they fill is what the
-- ground was weighed with; the others are goods for a shop (`goods`, those the stock leaves past the reserve, `extra`
-- of them a stat's worth). Counted as points of any potion, a Marksman that bought white potions by the thousand
-- bought none of the potion its ground chose after one killed it, and died again on the white ones
-- (docs/bot-history.ko.md 2026-12-16).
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

-- How many seconds the bot hunts on what it has, all but `owes` meso of it, at `needs`: the potion it buys for HP and
-- for MP (`pot`) and how much of it a second there takes (`rate`). Its meso and loot past what it keeps for its ways buy
-- what it runs short of, and so do the potions it carries for the other that it has no use for in that time and those
-- the hunt does not drink (bag.stock), at what a shop pays for them. What it has of both lasts until the first of the
-- two is gone; from then on it buys that one, and spends on each what a second takes of it. The drinks it keeps to get
-- back to town on (bag.RESERVE) are none of it.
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

-- The potions the bot has no use for in `seconds` of hunting at `needs`, as item -> count: those the hunt does not
-- drink past the reserve (bag.stock), and of those it drinks what `seconds` leave, those a shop pays most a point for
-- first.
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
            -- A potion that fills both is no good to sell for the one while the hunt drinks it for the other.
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

-- Whether item `id` is what the bot's weapon fires (s.ammo).
function bag.fires(s, id)
    return s.ammo ~= nil and math.floor(id / s.ammo.of) == s.ammo.kind
end

-- The drink lines Go's hunt asks the brain again below, as shares: of HP, and of MP while the bot has a drink of it.
-- They move with what a blow takes (bag.band), so every decision tells them anew. With them go the HP line where no
-- blow lands (hp_floor) and the HP the bot keeps above the hardest blow (hp_room), from which Go finds the line of a
-- ground it weighs.
function bag.lines(s)
    return {
        hp = bag.band(s, "hp").low,
        hp_floor = bag.band(s, "hp", 0).low,
        hp_room = DANGER_ROOM * s.max_hp,
        mp = bag.drinks(s, "mp") > 0 and bag.band(s, "mp").low or nil,
    }
end

-- What sends the bot back to town from Go's hunt.
function bag.limits(s)
    return {
        projectiles = bag.needs_projectiles(s) and SHOTS or nil,
        free_slots = SLOTS,
    }
end

-- Why the bot must go back to town, or nil when it carries enough. It carries drinks for every pool its hunt drinks
-- from: HP for the blows, MP for its attacks and for Magic Guard's share of a blow, which takes it all from HP where it
-- finds no MP; a mage out of MP drinks hunts on with the swing of its staff. Town has those only for a bot that affords
-- them (affords(s, stat)).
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
