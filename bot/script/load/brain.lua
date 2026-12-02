-- Load bot brain: decide(s) picks one action from the snapshot s and returns it with the branch that chose it.
-- Globals are this bot's memory; world queries (grounds, route, shops, scroll_to, item, skill, zone, spot,
-- blocked, log) come from Go. The tree is documented in docs/bot-brain.ko.md.

local NEAREST_TOWN_SCROLL = 2030000

-- Buffs a player keeps up while hunting, by skill id.
local BUFFS = {
    [1001003] = true, -- Iron Body
    [1101006] = true, -- Rage
    [1111002] = true, -- Combo Attack
    [1301006] = true, -- Iron Will
    [1301007] = true, -- Hyper Body
    [2001002] = true, -- Magic Guard
    [2001003] = true, -- Magic Armor
    [2101001] = true, -- Meditation (F/P)
    [2201001] = true, -- Meditation (I/L)
    [2301003] = true, -- Invincible
    [2301004] = true, -- Bless
    [3001003] = true, -- Focus
    [3101004] = true, -- Soul Arrow (bow)
    [3201004] = true, -- Soul Arrow (crossbow)
    [4101004] = true, -- Haste (claw)
    [4201003] = true, -- Haste (dagger)
}

local HEAL = 2301002

-- Buffs that reach party members standing in the skill's area, so the party gathers before they are cast.
local PARTY_BUFFS = {
    [1301007] = true, -- Hyper Body
    [2101001] = true, -- Meditation (F/P)
    [2201001] = true, -- Meditation (I/L)
    [2301004] = true, -- Bless
    [4101004] = true, -- Haste (claw)
    [4201003] = true, -- Haste (dagger)
}

local RALLY_REACH = 120

-- Memory of this bot.
ground = nil                                     -- the hunting ground it chose
deaths = {}                                      -- map -> deaths there
supply = { hp = 40, mp = 40, projectiles = 800 } -- how much it carries out, raised when it dies short of potions
last_hunt = nil                                  -- map of the last hunt, for the death review

local function ratio(a, b)
    if b <= 0 then
        return 1
    end
    return a / b
end

local function count(s, id)
    return s.items[id] or 0
end

-- Potions the bot carries for HP or MP, best first.
local function potions(s, stat)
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

local function potion_count(s, stat)
    local total = 0
    for _, p in ipairs(potions(s, stat)) do
        total = total + p.n
    end
    return total
end

-- The smallest potion that covers what is missing, so big ones last.
local function pick_potion(s, stat, missing)
    local list = potions(s, stat)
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

local function is_mage(s)
    return math.floor(s.class % 1000 / 100) == 2
end

local function needs_projectiles(s)
    return s.ranged and not s.soul_arrow
end

-- Attack skills the bot has, best first, for the given ground: weak elements first, immune ones never, Heal
-- first on an undead ground.
local function attacks(s, g)
    local list = {}
    for id in pairs(s.skills) do
        local sk = skill(id)
        if sk ~= nil and sk.attack and id ~= HEAL then
            local score = math.max(sk.damage, sk.mad * 3, 100) * math.max(sk.attack_count, 1) * math.max(sk.mob_count, 1)
            if g ~= nil and sk.elem ~= "" then
                if (g.immune[sk.elem] or 0) > 0.3 then
                    score = 0
                else
                    score = score * (1 + (g.weak[sk.elem] or 0))
                end
            end
            if score > 0 then
                list[#list + 1] = { id = id, score = score }
            end
        end
    end
    table.sort(list, function(p, q) return p.score > q.score end)
    local ids = {}
    if g ~= nil and s.skills[HEAL] ~= nil and g.undead > 0.5 then
        ids[1] = HEAL
    end
    for _, e in ipairs(list) do
        ids[#ids + 1] = e.id
    end
    ids[#ids + 1] = 0
    return ids
end

-- How well the bot does on a ground: kills it can make against the hits it takes, the element of its best
-- attack, and the deaths it had there.
local function score_ground(s, g)
    if blocked({ kind = "hunt", map = g.map }) then
        return nil
    end
    local level_gap = g.level - s.level
    if level_gap > 3 or level_gap < -12 then
        return nil
    end
    local touch = math.max(1, g.touch * g.touch * 0.0078 - s.pdd * 0.25)
    if touch * 4 > s.max_hp then
        return nil
    end
    local score = g.exp / math.max(g.hp, 1) * 100 - touch / s.max_hp * 50 + g.spawns * 0.2
    score = score - math.max(0, level_gap) * 2 - math.max(0, -level_gap - 5)
    if s.skills[HEAL] ~= nil then
        score = score + g.undead * 20
    end
    for id in pairs(s.skills) do
        local sk = skill(id)
        if sk ~= nil and sk.attack and sk.elem ~= "" then
            score = score + (g.weak[sk.elem] or 0) * 10 - (g.immune[sk.elem] or 0) * 15
        end
    end
    score = score - (deaths[g.map] or 0) * 15
    local _, steps = route(s.map, g.map)
    if steps == nil then
        return nil
    end
    score = score - steps * 0.5
    return score
end

local function choose_ground(s)
    local best, best_score = nil, nil
    for _, g in ipairs(grounds(s.level - 15, s.level + 3, s.map)) do
        local sc = score_ground(s, g)
        if sc ~= nil and (best_score == nil or sc > best_score) then
            best, best_score = g, sc
        end
    end
    if best ~= nil then
        log(string.format("ground %d lv%.1f score %.1f", best.map, best.level, best_score))
    end
    return best
end

-- What the bot should buy in a town before it goes out, as {item, count} by priority.
local function shopping(s, town)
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
            sold[id] = { npc = sh.npc, map = sh.map, price = price }
        end
    end
    if count(s, NEAREST_TOWN_SCROLL) < 2 and sold[NEAREST_TOWN_SCROLL] ~= nil then
        want(NEAREST_TOWN_SCROLL, 2 - count(s, NEAREST_TOWN_SCROLL), sold[NEAREST_TOWN_SCROLL].price)
    end
    for _, stat in ipairs({ "hp", "mp" }) do
        local have = potion_count(s, stat)
        if have < supply[stat] then
            local best, best_gain = nil, 0
            for id, entry in pairs(sold) do
                local it = item(id)
                if it ~= nil and it.move_to <= 0 then
                    local gain = it[stat]
                    local other = stat == "hp" and it.mp or it.hp
                    if gain > best_gain and other == 0 and entry.price * supply[stat] <= budget then
                        best, best_gain = id, gain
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
            if (s.weapon_type == 45 and math.floor(id / 1000) == 2060) or (s.weapon_type == 46 and math.floor(id / 1000) == 2061) then
                want(id, supply.projectiles - s.projectiles, entry.price)
                break
            end
        end
    end
    return wants, sold
end

local function needs_town(s)
    if potion_count(s, "hp") == 0 and s.hp < s.max_hp * 0.5 then
        return "no_hp_potion"
    end
    if potion_count(s, "hp") < 5 then
        return "hp_potions"
    end
    if needs_projectiles(s) and s.projectiles < 50 then
        return "projectiles"
    end
    if s.free_etc < 2 or s.free_use < 1 then
        return "full"
    end
    return nil
end

-- One step toward map `to`: a portal on the way, or a return scroll when no walk leads there.
local function travel(s, to, why)
    local portal = route(s.map, to)
    local step = { kind = "portal", map = s.map, portal = portal }
    if portal ~= nil and not blocked(step) then
        return step, why .. ".walk"
    end
    if town_of(s.map) == nil and count(s, NEAREST_TOWN_SCROLL) > 0 then
        return { kind = "scroll", item = NEAREST_TOWN_SCROLL }, why .. ".scroll"
    end
    local scroll = scroll_to(to)
    if scroll ~= 0 and count(s, scroll) > 0 then
        return { kind = "scroll", item = scroll }, why .. ".scroll_to"
    end
    return { kind = "hold" }, why .. ".stuck"
end

-- A death means the ground was too hard or the bot went out short; remember which.
local function review_death(s)
    if last_hunt == nil then
        return
    end
    if potion_count(s, "hp") > 5 then
        deaths[last_hunt] = (deaths[last_hunt] or 0) + 1
        log("died with potions on " .. last_hunt .. ": ground too hard")
        ground = nil
    else
        supply.hp = math.min(supply.hp + 30, 300)
        log("died out of potions: carry " .. supply.hp)
    end
end

local function find_ground(s, map)
    for _, g in ipairs(grounds(0, 300, s.map)) do
        if g.map == map then
            return g
        end
    end
    return nil
end

-- Mates of a joined party standing in my map.
local function mates_here(s)
    local list = {}
    if s.party == nil or not s.party.joined then
        return list
    end
    for _, m in ipairs(s.party.mates) do
        if m.joined and m.map == s.map then
            list[#list + 1] = m
        end
    end
    return list
end

local function near(s, x, y)
    return math.abs(s.x - x) <= RALLY_REACH and math.abs(s.y - y) <= 60
end

-- A party buff waits until the mates in the map stand near; the call ends on its own after a while.
local function cast_party_buff(s, id)
    local here = mates_here(s)
    if #here == 0 then
        return { kind = "cast", skill = id }, "buff"
    end
    call_rally()
    local rally = s.party.rally
    for _, m in ipairs(here) do
        if not near(s, m.x, m.y) and (rally == nil or rally.age < 10) then
            return { kind = "hold" }, "rally.wait"
        end
    end
    return { kind = "cast", skill = id }, "rally.cast"
end

function decide(s)
    if s.events.dead then
        review_death(s)
    end
    if s.dead then
        return { kind = "revive" }, "dead"
    end

    -- Survive first.
    if s.hp < s.max_hp * 0.5 then
        local id = pick_potion(s, "hp", s.max_hp - s.hp)
        if id ~= nil then
            return { kind = "use", item = id }, "survive.hp"
        end
    end
    if s.mp < s.max_mp * 0.3 then
        local id = pick_potion(s, "mp", s.max_mp - s.mp)
        if id ~= nil then
            return { kind = "use", item = id }, "survive.mp"
        end
    end

    -- Answer a mate's call to gather.
    local rally = s.party ~= nil and s.party.rally or nil
    if rally ~= nil and not rally.mine and rally.map == s.map then
        if not near(s, rally.x, rally.y) then
            return { kind = "move", x = rally.x, y = rally.y }, "rally.go"
        end
        return { kind = "hold" }, "rally.hold"
    end

    -- Keep buffs up; a party buff gathers the party first.
    local calling = false
    for id in pairs(s.skills) do
        local left = s.buffs[id] or 0
        local sk = skill(id)
        local cast = { kind = "cast", skill = id }
        if (BUFFS[id] or PARTY_BUFFS[id]) and sk ~= nil and left < 5 and s.mp > sk.mp + 10 and not blocked(cast) then
            if PARTY_BUFFS[id] then
                return cast_party_buff(s, id)
            end
            return cast, "buff"
        end
        if PARTY_BUFFS[id] and left < 5 then
            calling = true
        end
    end
    if rally ~= nil and rally.mine and not calling then
        end_rally()
    end

    -- The leader picks the ground; mates hunt where it leads.
    if s.party ~= nil and not s.party.leader then
        if s.party.ground == 0 then
            return { kind = "hold" }, "party.wait"
        end
        if ground == nil or ground.map ~= s.party.ground then
            ground = find_ground(s, s.party.ground)
            if ground == nil then
                return { kind = "hold" }, "party.unknown_ground"
            end
        end
    elseif ground == nil or blocked({ kind = "hunt", map = ground.map }) then
        ground = choose_ground(s)
        if ground == nil then
            return { kind = "hold" }, "no_ground"
        end
        if s.party ~= nil then
            lead_to(ground.map)
        end
    end

    -- Supplies: shop in the town the bot is in for what is short, walking to the shop's building first.
    local town = town_of(s.map)
    if town ~= nil then
        local wants, sold = shopping(s, town)
        for _, w in ipairs(wants) do
            local entry = sold[w.item]
            local buy = { kind = "buy", npc = entry.npc, item = w.item, count = w.count }
            if not blocked(buy) then
                if s.map ~= entry.map then
                    return travel(s, entry.map, "supply")
                end
                return buy, "supply"
            end
        end
        if s.weapon_type == 47 and s.projectiles < supply.projectiles then
            for id, entry in pairs(sold) do
                local recharge = { kind = "buy", npc = entry.npc }
                if math.floor(id / 10000) == 207 and not blocked(recharge) then
                    if s.map ~= entry.map then
                        return travel(s, entry.map, "supply.recharge")
                    end
                    return recharge, "supply.recharge"
                end
            end
        end
    end

    local why = needs_town(s)
    if why ~= nil and town == nil then
        return travel(s, ground.town, "town." .. why)
    end

    if s.map ~= ground.map then
        return travel(s, ground.map, "go")
    end

    if s.events.empty then
        log("ground " .. ground.map .. " empty")
    end
    last_hunt = ground.map
    local lo, hi = zone(ground.map, s.party_index, s.party_size)
    local limits = { hp = 0.5, free_slots = 2 }
    if potion_count(s, "mp") > 0 then
        limits.mp = 0.3
    end
    if needs_projectiles(s) then
        limits.projectiles = 50
    end
    return {
        kind = "hunt",
        map = ground.map,
        skills = attacks(s, ground),
        zone = { lo, hi },
        ["until"] = limits,
    }, "hunt"
end
