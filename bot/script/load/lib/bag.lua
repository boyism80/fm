-- What the bot carries: potions, scrolls and projectiles, and whether it runs short of them.

local skills = require("lib.skills")

local bag = {}

bag.NEAREST_TOWN_SCROLL = 2030000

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
    local line = (danger or 0) / math.max(max, 1) + DANGER_ROOM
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

-- Potions the bot carries for HP or MP (stat): what each fills with `missing` missing (bag.gain), how many, and the
-- price of one.
function bag.potions(s, stat, missing)
    local list = {}
    for id, n in pairs(s.items) do
        local it = item(id)
        if it ~= nil and n > 0 and it.move_to <= 0 then
            local gain = bag.gain(s, it, stat, missing)
            local other = stat == "hp" and (it.mp + it.mp_rate) or (it.hp + it.hp_rate)
            if gain > 0 and other == 0 then
                list[#list + 1] = { id = id, gain = gain, n = n, price = price(id) or it.price }
            end
        end
    end
    return list
end

-- The potions the shops of town sell for HP or MP (stat): what each fills of a drink, its price, and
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
            worth = worth + p.n * p.price
        end
    end
    return worth
end

-- The meso the bot has for the potions of one trip out: its share (SPEND) of the potions it carries and its meso alike,
-- so buying, which turns the one into the other, leaves it where it was.
function bag.outlay(s)
    return bag.SPEND * (bag.supply_worth(s) + s.meso)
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

function bag.needs_projectiles(s)
    return s.ammo ~= nil and not s.soul_arrow
end

-- Whether item `id` is what the bot's weapon fires (s.ammo).
function bag.fires(s, id)
    return s.ammo ~= nil and math.floor(id / s.ammo.of) == s.ammo.kind
end

-- What Go's hunt asks the brain again below: the drink lines of HP and, while the bot has a drink of it, of MP, and what
-- sends the bot back to town.
function bag.limits(s)
    return {
        hp = bag.band(s, "hp").low,
        mp = bag.drinks(s, "mp") > 0 and bag.band(s, "mp").low or nil,
        projectiles = bag.needs_projectiles(s) and SHOTS or nil,
        free_slots = SLOTS,
    }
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
    if bag.needs_projectiles(s) and s.projectiles < SHOTS then
        return "projectiles"
    end
    if s.free_etc < SLOTS or s.free_equip < SLOTS or s.free_use < 1 then
        return "full"
    end
    return nil
end

return bag
