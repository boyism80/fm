-- What the bot carries: potions, scrolls and projectiles, and whether it runs short of them.

local skills = require("lib.skills")

local bag = {}

bag.NEAREST_TOWN_SCROLL = 2030000

-- The highest drink line a ground may ask of the bot: past it a drink fills too little to hunt on.
bag.HIGHEST_LINE = 0.8

-- The share of its HP the bot keeps above the hardest blow it may meet (`danger`), so that blow never finds it under.
local DANGER_ROOM = 0.05

-- The share of its meso the bot spends on potions in town; the rest pays its ways (scrolls, taxis, tickets).
bag.SPEND = 0.8

-- The seconds of hunting the bot wants potions for as it leaves town, and the most it buys them for, as a player fills
-- up and hunts for long.
bag.STOCK = 1800
bag.FULL = 3600

-- The drinks of HP and of MP the bot keeps to get back to town on (needs_town).
bag.RESERVE = 2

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
        danger = (danger or s.danger_mp) + skills.dearest(s)
    else
        local berserk = s.skills[skills.BERSERK] ~= nil and skill(skills.BERSERK) or nil
        if berserk ~= nil and berserk.x > 0 then
            band = { low = berserk.x / 200, high = berserk.x / 100 }
        end
        danger = danger or s.danger
    end
    local line = (danger or 0) / math.max(max, 1) + DANGER_ROOM
    if line > band.low then
        band.low = line
        band.high = math.max(band.high, math.min(1, line + 0.2))
    end
    return band
end

-- What one drink fills of HP or MP: the band between the drink line and the top.
function bag.missing(s, stat)
    local band = bag.band(s, stat)
    return (stat == "hp" and s.max_hp or s.max_mp) * (band.high - band.low)
end

-- What drinking a potion `it` gives back of `stat` at the drink line: what it restores, but no more than is missing.
function bag.gain(s, it, stat)
    local max = stat == "hp" and s.max_hp or s.max_mp
    local gain = it[stat] + it[stat .. "_rate"] * max / 100
    return math.min(gain, bag.missing(s, stat))
end

function bag.count(s, id)
    return s.items[id] or 0
end

-- Potions the bot carries for HP or MP, best first.
function bag.potions(s, stat)
    local list = {}
    for id, n in pairs(s.items) do
        local it = item(id)
        if it ~= nil and n > 0 and it.move_to <= 0 then
            local gain = bag.gain(s, it, stat)
            local other = stat == "hp" and (it.mp + it.mp_rate) or (it.hp + it.hp_rate)
            if gain > 0 and other == 0 then
                list[#list + 1] = { id = id, gain = gain, n = n }
            end
        end
    end
    table.sort(list, function(p, q) return p.gain < q.gain end)
    return list
end

-- The potions the shops of town sell for HP or MP (stat): what each fills, drunk at the drink line, its price, and
-- that price a point (`per`).
function bag.sold(s, town, stat)
    local list = {}
    for _, sh in ipairs(shops(town)) do
        for id, price in pairs(sh.items) do
            local it = price > 0 and item(id) or nil
            if it ~= nil and it.move_to <= 0 then
                local other = stat == "hp" and (it.mp + it.mp_rate) or (it.hp + it.hp_rate)
                local gain = bag.gain(s, it, stat)
                if other == 0 and gain > 0 then
                    list[#list + 1] = { id = id, gain = gain, price = price, per = price / gain }
                end
            end
        end
    end
    return list
end

-- What the potions the bot carries for HP and MP cost at the shops.
function bag.supply_worth(s)
    local worth = 0
    for _, stat in ipairs({ "hp", "mp" }) do
        for _, p in ipairs(bag.potions(s, stat)) do
            worth = worth + p.n * (price(p.id) or item(p.id).price)
        end
    end
    return worth
end

-- The meso the bot has for the potions of one trip out: its share (SPEND) of the potions it carries and its meso alike,
-- so buying, which turns the one into the other, leaves it where it was.
function bag.outlay(s)
    return bag.SPEND * (bag.supply_worth(s) + s.meso)
end

-- What the potions the bot carries for HP or MP fill, drunk at the drink line.
function bag.held(s, stat)
    local total = 0
    for _, p in ipairs(bag.potions(s, stat)) do
        total = total + p.n * p.gain
    end
    return total
end

-- How many drinks the potions the bot carries for HP or MP make: each drink fills what is missing at the drink line,
-- so a bot with more HP needs more of the same potion for one.
function bag.drinks(s, stat)
    return bag.held(s, stat) / bag.missing(s, stat)
end

-- The smallest potion that covers what is missing, so big ones last.
function bag.pick_potion(s, stat, missing)
    local list = bag.potions(s, stat)
    for _, p in ipairs(list) do
        if p.gain >= missing * 0.6 then
            return p.id
        end
    end
    if #list > 0 then
        return list[#list].id
    end
    return nil
end

function bag.needs_projectiles(s)
    return s.ranged and not s.soul_arrow
end

-- Whether item `id` is what the bot's bow or crossbow shoots.
function bag.shoots(s, id)
    return (s.weapon_type == 45 and math.floor(id / 1000) == 2060) or
        (s.weapon_type == 46 and math.floor(id / 1000) == 2061)
end

-- The kind (id / 10000) of what the bot's claw or gun fires, stars or bullets, which a shop recharges in their slots;
-- nil for a weapon that fires what it buys anew, or nothing.
function bag.recharged(s)
    if s.weapon_type == 47 then
        return 207
    end
    if s.weapon_type == 49 then
        return 233
    end
    return nil
end

-- Why the bot must go back to town, or nil when it carries enough. It carries drinks for every pool a blow takes:
-- HP, and MP while Magic Guard takes its share of the blow there (`s.danger_mp`), for a blow that finds no MP takes
-- it all from HP; town has those only for a bot that affords them (affords(s, stat)).
function bag.needs_town(s, affords)
    for _, stat in ipairs({ "hp", "mp" }) do
        if (stat == "hp" or s.danger_mp > 0) and bag.drinks(s, stat) < bag.RESERVE and affords(s, stat) then
            local max = stat == "hp" and s.max_hp or s.max_mp
            if bag.drinks(s, stat) == 0 and s[stat] < max * bag.band(s, stat).low then
                return "no_" .. stat .. "_potion"
            end
            return stat .. "_potions"
        end
    end
    if bag.needs_projectiles(s) and s.projectiles < 50 then
        return "projectiles"
    end
    if s.free_etc < 2 or s.free_equip < 2 or s.free_use < 1 then
        return "full"
    end
    return nil
end

return bag
