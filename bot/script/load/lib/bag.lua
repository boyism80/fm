-- What the bot carries: potions, scrolls and projectiles, and whether it runs short of them.

local bag = {}

bag.NEAREST_TOWN_SCROLL = 2030000

function bag.count(s, id)
    return s.items[id] or 0
end

-- Potions the bot carries for HP or MP, best first.
function bag.potions(s, stat)
    local list = {}
    for id, n in pairs(s.items) do
        local it = item(id)
        if it ~= nil and n > 0 and it.move_to <= 0 then
            local gain = it[stat] + it[stat .. "_rate"] * (stat == "hp" and s.max_hp or s.max_mp) / 100
            local other = stat == "hp" and (it.mp + it.mp_rate) or (it.hp + it.hp_rate)
            if gain > 0 and other == 0 then
                list[#list + 1] = { id = id, gain = gain, n = n }
            end
        end
    end
    table.sort(list, function(p, q) return p.gain < q.gain end)
    return list
end

function bag.potion_count(s, stat)
    local total = 0
    for _, p in ipairs(bag.potions(s, stat)) do
        total = total + p.n
    end
    return total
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

-- Why the bot must go back to town, or nil when it carries enough.
function bag.needs_town(s)
    if bag.potion_count(s, "hp") == 0 and s.hp < s.max_hp * 0.5 then
        return "no_hp_potion"
    end
    if bag.potion_count(s, "hp") < 5 then
        return "hp_potions"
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
