-- Load bot brain: the activity tree at the end (`tree`) leads from the snapshot s to one action and the branch that
-- chose it, after `observe(s)` takes in what happened.
-- Globals are this bot's memory; world queries (grounds, route, walk_time, shops, scroll_town, item, skill, zone, spot,
-- return_map, blocked, log) come from Go. The tree is documented in docs/bot-brain.ko.md.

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

-- How a party buff gathers the party, by the variant under trial (docs/bot-history.ko.md 2026-12-03):
-- gather waits up to 10 s for mates within 120, wide waits up to 5 s for mates within 250, none casts at once.
-- none earned the most exp in the 5-minute comparison and is the default.
local RALLIES = {
    gather = { reach = 120, wait = 10 },
    wide = { reach = 250, wait = 5 },
    none = { reach = 0, wait = 0 },
}
local RALLY = RALLIES[VARIANT] or RALLIES.none
local RALLY_REACH = RALLY.reach
local TAXI_TALK = 5  -- seconds the talk with a taxi driver takes
local BOARDING = 10  -- seconds from the gate to the boarding clerk's last word: the walk across the station and the talk
local SCROLL_USE = 1 -- seconds reading a return scroll and the warp take
local MESO_RATE = 5  -- meso a second a bot earns hunting before its own trips tell (measured 2026-12-03)
-- Ships a player knows: the line whose timetable they keep, who sells the ticket (and which line of its list), who
-- lets the bot board, the tickets below and from level 30, and where the ship lands.
local FERRIES = {
    { line = "Boats", seller = 1032007, boarder = 1032008, tickets = { 4031044, 4031045 }, min_level = 15, waiting = 101000301, deck = 200090010, cabin = 200090011, dest = 200000100 },
    { line = "Boats", seller = 2012000, seller_option = 1, usher = 2012006, usher_option = 1, boarder = 2012001, tickets = { 4031046, 4031047 }, min_level = 0, waiting = 200000112, deck = 200090000, cabin = 200090001, dest = 101000300 },
}
-- Drivers who ask first what the bot wants, and the line of that menu that leads to their list of towns.
local TAXI_MENU = { [1002000] = 2 }
-- Seconds of hunting a ground choice is weighed over: a ground that takes t seconds to reach loses t of them. 20
-- minutes beat 10 minutes and 0.5 points a portal in the 8-minute comparison (docs/bot-history.ko.md 2026-12-03).
local HORIZON = 1200
local VOYAGE_LIMIT = 1500 -- seconds a voyage may take before the bot stops waiting for it
local SELL_AT = 8         -- free etc or equipment slots below this sell the loot in town
local SHORT_TRIP = 300    -- seconds; potions that run out sooner than this mean the ground burns them too fast

-- Memory of this bot.
deaths = {}                                      -- map -> deaths there that showed it too hard, when solo
supply = { hp = 40, mp = 40, projectiles = 800 } -- how much it carries out, raised when it dies short of potions
out_since = nil                                  -- when the bot last started hunting on what it bought in town
out_worth = nil                                  -- what its meso and loot were worth then
earned = { worth = 0, seconds = 0 }              -- the meso and loot it gained hunting and the seconds it hunted
carries = {}                                     -- stat -> the potion it last carried for it

-- The activity nodes keep the state of what the bot is doing in them; the tree at the end puts them together.
local VOYAGE = { name = "voyage" } -- aboard: the ship the bot boarded, and since when
local HUNT = { name = "hunt" }     -- ground: the hunting ground it chose
-- errand: { town, orders, tried, over } of the town the bot is in. Town errands are lists of orders, as fb's crew
-- orders: a walk to each shop and the trades there, each needing that walk. An order runs only when the orders it
-- needs are done; one that fails or is skipped skips the orders that need it, and is not planned again in the same
-- visit. A list that ends is planned once more for what is still short, and the visit's errands are over when that
-- plan is empty.
local UPKEEP = { name = "upkeep" }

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

-- Attack skills the bot has for the given ground, each with what one hit of it on one mob is worth (`power`): weak
-- elements more, immune ones never, Heal above all on an undead ground. The hunt swings the one worth most on the
-- mobs it would reach, so the list is in order of what each is worth on a full crowd.
local function attacks(s, g)
    local list = {}
    for id in pairs(s.skills) do
        local sk = skill(id)
        if sk ~= nil and sk.attack and id ~= HEAL then
            local power = math.max(sk.damage, sk.mad * 3, 100) * math.max(sk.attack_count, 1)
            if g ~= nil and sk.elem ~= "" then
                if (g.immune[sk.elem] or 0) > 0.3 then
                    power = 0
                else
                    power = power * (1 + (g.weak[sk.elem] or 0))
                end
            end
            if power > 0 then
                list[#list + 1] = { id = id, power = power, crowd = power * math.max(sk.mob_count, 1) }
            end
        end
    end
    table.sort(list, function(p, q) return p.crowd > q.crowd end)
    if g ~= nil and s.skills[HEAL] ~= nil and g.undead > 0.5 then
        table.insert(list, 1, { id = HEAL, power = math.huge })
    end
    list[#list + 1] = { id = 0, power = 100 }
    return list
end

-- A trip out ends, by coming back to town or by dying: the meso it picked up and what its loot sells for count
-- toward what it earns.
local function end_trip(s)
    if out_since ~= nil then
        earned.worth = earned.worth + s.meso + s.loot - out_worth
        earned.seconds = earned.seconds + os.time() - out_since
    end
    out_since, out_worth = nil, nil
end

-- Whether item `id` is what the bot's bow or crossbow shoots.
local function shoots(s, id)
    return (s.weapon_type == 45 and math.floor(id / 1000) == 2060) or
        (s.weapon_type == 46 and math.floor(id / 1000) == 2061)
end

-- What it costs at the shops to fill what the bot carries out from nothing: two nearest-town scrolls, its supply of
-- the potion it carries most of for HP and for MP (or the one it last carried), and its arrows.
local function restock(s)
    local total = 2 * (price(NEAREST_TOWN_SCROLL) or 0)
    for _, stat in ipairs({ "hp", "mp" }) do
        local most = nil
        for _, p in ipairs(potions(s, stat)) do
            if price(p.id) ~= nil and (most == nil or p.n > most.n) then
                most = p
            end
        end
        if most ~= nil then
            carries[stat] = most.id
        end
        if carries[stat] ~= nil then
            total = total + supply[stat] * price(carries[stat])
        end
    end
    if s.ranged and s.weapon_type ~= 47 then
        for id, n in pairs(s.items) do
            if n > 0 and shoots(s, id) and price(id) ~= nil then
                total = total + supply.projectiles * price(id)
                break
            end
        end
    end
    return total
end

-- The seconds of hunting a price costs the bot: only meso it needs for its next supply are worth the time to earn
-- them back, so a bot rich past that spends for free.
local function money_time(s, cost)
    local rate = MESO_RATE
    if earned.seconds > 0 then
        rate = earned.worth / earned.seconds
    end
    local spare = math.max(s.meso - restock(s), 0)
    return math.max(cost - spare, 0) / rate
end

-- The taxi the bot can take from map `from` to the town of map `to`, with the ride: a taxi drives only on its own
-- land to the towns its list shows, the bot pays the fare, and a ride that failed lately waits.
local function cab_to(s, from, to, dest_town)
    local cab = taxi(from, to)
    if cab == nil or dest_town == nil or town_of(from) == dest_town then
        return nil
    end
    cab.fare = cab.fares[dest_town]
    if cab.fare == nil or s.meso < cab.fare then
        return nil
    end
    local go = { kind = "ride", npc = cab.npc, map = dest_town, count = TAXI_MENU[cab.npc] }
    if blocked(go) then
        return nil
    end
    return cab, go
end

-- Where the walk to a ship ends: its boarding clerk, or the usher who takes the bot to the clerk's platform.
local function ferry_gate(f)
    return npc_map(f.usher or f.boarder)
end

-- How long the way over land from map `from` to map `to` takes: by walking, or by a taxi, through the walk to the
-- driver, the talk, and the walk from the town it drops the bot in. The taxi comes back when it is the faster.
local function overland(s, from, to, dest_town)
    local walk = walk_time(from, to)
    local cab = cab_to(s, from, to, dest_town)
    if cab == nil then
        return walk
    end
    local to_cab, from_town = walk_time(from, cab.map), walk_time(dest_town, to)
    if to_cab == nil or from_town == nil then
        return walk
    end
    local ride = to_cab + TAXI_TALK + from_town + money_time(s, cab.fare)
    if walk ~= nil and walk <= ride then
        return walk
    end
    return ride, cab
end

-- How long the way from map `from` to map `to` takes, and how the bot goes there: over land, or by a return scroll
-- the bot carries, read at `from`, and the way over land from the scroll's town. Nil means walking. A fare or a
-- scroll costs the seconds of hunting its price is worth to the bot. `spent` is a scroll an earlier leg of the same
-- way reads, one fewer to read here.
local function trip(s, from, to, dest_town, spent)
    local best, cab = overland(s, from, to, dest_town)
    local how = cab and { cab = cab } or nil
    for id, n in pairs(s.items) do
        if id == spent then
            n = n - 1
        end
        local town = n > 0 and scroll_town(id, from) or nil
        if town ~= nil and not blocked({ kind = "scroll", map = from, item = id }) then
            local after = overland(s, town, to, dest_town)
            local seconds = after and SCROLL_USE + money_time(s, price(id) or item(id).price) + after
            if seconds ~= nil and (best == nil or seconds < best) then
                best, how = seconds, { scroll = id }
            end
        end
    end
    return best, how
end

-- How many deaths showed a map too hard: the bot's own when solo, every member's in a party.
local function hardness(s, map)
    if s.party ~= nil then
        return s.party.hard[map] or 0
    end
    return deaths[map] or 0
end

-- How well the bot does on a ground: the exp its swings earn there against the best ground it could pick (Go
-- weighs how often its attack lands and how much of a mob's HP it takes), the hits it takes, the element of its
-- best attack, and the deaths it had there.
local function score_ground(s, g, top_yield)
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
    if g.yield <= 0 then
        return nil
    end
    local score = g.yield / top_yield * 30 - touch / s.max_hp * 50 + g.spawns * 0.2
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
    score = score - hardness(s, g.map) * 15
    local seconds
    if g.voyage ~= nil then
        local gate = ferry_gate(g.voyage)
        local to_gate, way = trip(s, s.map, gate, town_of(gate))
        local from_dock = trip(s, g.voyage.dest, g.map, g.town, way and way.scroll)
        if to_gate == nil or from_dock == nil then
            return nil
        end
        local _, lands = sailing(g.voyage.line, to_gate)
        seconds = lands + from_dock
    else
        seconds = trip(s, s.map, g.map, g.town)
        if seconds == nil then
            return nil
        end
    end
    return score - g.yield / top_yield * 30 * math.min(seconds / HORIZON, 1)
end

-- The ship that takes the bot from where it is toward map `to`, when the walk does not reach it.
local function ferry_to(s, to)
    for _, f in ipairs(FERRIES) do
        if s.level >= f.min_level and route(s.map, ferry_gate(f)) ~= nil and route(f.dest, to) ~= nil then
            return f
        end
    end
    return nil
end

-- The map a nearest-town scroll takes the bot to, when it is out of town and carries one.
local function scroll_home(s)
    if town_of(s.map) ~= nil or count(s, NEAREST_TOWN_SCROLL) == 0 then
        return nil
    end
    return return_map(s.map)
end

-- Grounds the bot can walk to, grounds the towns of the return scrolls it carries open, and grounds across the sea,
-- which weigh a voyage more.
local function candidates(s)
    local list, seen = {}, {}
    for _, g in ipairs(grounds(s.level - 15, s.level + 3, s.map)) do
        seen[g.map] = true
        list[#list + 1] = g
    end
    for id, n in pairs(s.items) do
        local town = n > 0 and scroll_town(id, s.map) or nil
        if town ~= nil then
            for _, g in ipairs(grounds(s.level - 15, s.level + 3, town)) do
                if not seen[g.map] then
                    seen[g.map] = true
                    list[#list + 1] = g
                end
            end
        end
    end
    for _, f in ipairs(FERRIES) do
        if s.level >= f.min_level and route(s.map, ferry_gate(f)) ~= nil then
            for _, g in ipairs(grounds(s.level - 15, s.level + 3, f.dest)) do
                if not seen[g.map] and route(f.dest, g.map) ~= nil then
                    seen[g.map] = true
                    g.voyage = f
                    list[#list + 1] = g
                end
            end
        end
    end
    return list
end

local function choose_ground(s)
    local list, top_yield = candidates(s), 0
    for _, g in ipairs(list) do
        top_yield = math.max(top_yield, g.yield)
    end
    local best, best_score = nil, nil
    for _, g in ipairs(list) do
        local sc = score_ground(s, g, top_yield)
        if sc ~= nil and (best_score == nil or sc > best_score) then
            best, best_score = g, sc
        end
    end
    if best ~= nil then
        best.hard = hardness(s, best.map)
        log(string.format("ground %d lv%.1f yield %.2f/%.2f score %.1f", best.map, best.level, best.yield, top_yield,
            best_score))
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
            if price > 0 then
                sold[id] = { npc = sh.npc, map = sh.map, price = price }
            end
        end
    end
    if count(s, NEAREST_TOWN_SCROLL) < 2 and sold[NEAREST_TOWN_SCROLL] ~= nil then
        want(NEAREST_TOWN_SCROLL, 2 - count(s, NEAREST_TOWN_SCROLL), sold[NEAREST_TOWN_SCROLL].price)
    end
    for _, stat in ipairs({ "hp", "mp" }) do
        local have = potion_count(s, stat)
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
            if shoots(s, id) then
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
    if s.free_etc < 2 or s.free_equip < 2 or s.free_use < 1 then
        return "full"
    end
    return nil
end

-- The next portal of the walk to map `to`, unless no walk leads there or that portal failed lately; with the
-- number of portals the walk takes.
local function walk(s, to)
    local portal, steps = route(s.map, to)
    local step = { kind = "portal", map = s.map, portal = portal }
    if portal == nil or blocked(step) then
        return nil
    end
    return step, steps
end

-- A taxi to the town of map `to` when the walk there is long; a taxi drives only on its own land: walk to the
-- driver first.
local function ride(s, to, dest_town, why)
    local cab, go = cab_to(s, s.map, to, dest_town)
    if cab == nil then
        return nil
    end
    if s.map ~= cab.map then
        local step = walk(s, cab.map)
        if step == nil then
            return nil
        end
        return step, why .. ".to_taxi"
    end
    return go, why .. ".taxi"
end

-- The way to a ship's gate takes whatever the bot has, so a voyage and a trip call each other.
local travel

-- A ship toward map `to`: buy the ticket of the bot's level at the seller, have the usher take the bot to the
-- platform where the station has one, then board at the clerk; the bot then waits aboard until the ship lands.
local function voyage(s, to, why)
    local f = ferry_to(s, to)
    if f == nil then
        return nil
    end
    local ticket = s.level < 30 and f.tickets[1] or f.tickets[2]
    local talk, via
    if count(s, ticket) == 0 then
        talk, via = { kind = "talk", npc = f.seller, item = ticket, count = f.seller_option }, why .. ".ticket"
    elseif f.usher ~= nil and route(s.map, npc_map(f.boarder)) == nil then
        talk, via = { kind = "talk", npc = f.usher, count = f.usher_option }, why .. ".usher"
    else
        talk, via = { kind = "talk", npc = f.boarder, count = 1 }, why .. ".board"
    end
    if blocked(talk) then
        return { kind = "hold" }, via .. ".wait"
    end
    local at = npc_map(talk.npc)
    if s.map ~= at then
        return travel(s, at, via, town_of(at))
    end
    if talk.npc == f.boarder then
        -- A player knows the timetable: the clerk takes tickets for a while after the ship docks, and the bot waits
        -- at the gate until the clerk will still take its ticket when the talk ends.
        if sailing(f.line, BOARDING) > 0 then
            return { kind = "hold" }, via .. ".dock"
        end
        VOYAGE.aboard = { ferry = f, station = at, since = os.time() }
    end
    return talk, via
end

-- One step toward map `to` of town `dest_town` by the quickest way the bot has: a return scroll, a taxi, or a portal
-- on the walk; a ship when none leads there, and a nearest-town scroll out when nothing does.
function travel(s, to, why, dest_town)
    dest_town = dest_town or town_of(to)
    local _, how = trip(s, s.map, to, dest_town)
    if how ~= nil and how.scroll ~= nil then
        return { kind = "scroll", map = s.map, item = how.scroll }, why .. ".scroll"
    end
    if how ~= nil and how.cab ~= nil then
        local act, via = ride(s, to, dest_town, why)
        if act ~= nil then
            return act, via
        end
    end
    local step = walk(s, to)
    if step ~= nil then
        return step, why .. ".walk"
    end
    local act, via = voyage(s, to, why)
    if act ~= nil then
        return act, via
    end
    if scroll_home(s) ~= nil then
        return { kind = "scroll", map = s.map, item = NEAREST_TOWN_SCROLL }, why .. ".scroll_out"
    end
    return { kind = "hold" }, why .. ".stuck"
end

local order_seq = 0

local function trade_key(act)
    return act.kind .. ":" .. (act.npc or 0) .. ":" .. (act.item or 0)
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
    if s.weapon_type == 47 and s.projectiles < supply.projectiles then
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

-- An order's result comes back with its number on the action that ran it.
local function settle_errand(s)
    local last = s.last
    if UPKEEP.errand == nil or last == nil or last.order == 0 then
        return
    end
    for _, o in ipairs(UPKEEP.errand.orders) do
        if o.id == last.order and o.state == "pending" then
            o.state = last.ok and "done" or "failed"
            if not last.ok then
                UPKEEP.errand.tried[trade_key(o.act)] = true
            end
        end
    end
end

-- The next action of the errand list, or nil when every order is over. A trade the bot comes back to from elsewhere
-- walks to its shop again; trades done stay done.
local function run_errands(s)
    local by_id = {}
    for _, o in ipairs(UPKEEP.errand.orders) do
        by_id[o.id] = o
    end
    for _, o in ipairs(UPKEEP.errand.orders) do
        if o.state == "pending" then
            for _, n in ipairs(o.needs or {}) do
                local need = by_id[n].state
                if need == "failed" or need == "skipped" then
                    o.state = "skipped"
                    UPKEEP.errand.tried[trade_key(o.act)] = true
                end
            end
        end
        if o.state == "pending" and o.walk ~= nil then
            if s.map == o.walk then
                o.state = "done"
            else
                local act, via = travel(s, o.walk, "supply." .. o.why)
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

-- What the bot does in the town it is in: the errand list of this visit, planned as it comes in.
local function errands(s, town)
    if UPKEEP.errand == nil or UPKEEP.errand.town ~= town then
        UPKEEP.errand = { town = town, tried = {}, orders = plan_errands(s, town, {}) }
    end
    while not UPKEEP.errand.over do
        local act, via = run_errands(s)
        if act ~= nil then
            return act, via
        end
        UPKEEP.errand.orders = plan_errands(s, town, UPKEEP.errand.tried)
        UPKEEP.errand.over = #UPKEEP.errand.orders == 0
    end
    return nil
end

-- A death means the map was too hard or the bot went out short; remember which. Dying with potions left, or after
-- the potions bought in town ran out within SHORT_TRIP, marks the map where it died too hard (a ground that burns
-- potions that fast is not worth the supply). Running out after a long trip means carrying more next time.
local function review_death(s)
    local lasted = out_since ~= nil and os.time() - out_since or nil
    end_trip(s)
    local left = potion_count(s, "hp")
    if left > 5 or (lasted ~= nil and lasted < SHORT_TRIP) then
        if s.party ~= nil then
            tell_hard(s.map)
        else
            deaths[s.map] = (deaths[s.map] or 0) + 1
        end
        log(string.format("died on %d after %ss with %d potions: too hard", s.map, tostring(lasted), left))
    elseif lasted ~= nil then
        supply.hp = math.min(supply.hp + 30, 300)
        log(string.format("died on %d out of potions after %ds: carry %d", s.map, lasted, supply.hp))
    else
        log(string.format("died on %d on the way with %d potions", s.map, left))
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
    if #here == 0 or RALLY.wait == 0 then
        return { kind = "cast", skill = id }, "buff"
    end
    call_rally()
    local rally = s.party.rally
    for _, m in ipairs(here) do
        if not near(s, m.x, m.y) and (rally == nil or rally.age < RALLY.wait) then
            return { kind = "hold" }, "rally.wait"
        end
    end
    return { kind = "cast", skill = id }, "rally.cast"
end

-- What every decision takes in before anything acts, so an event is not lost to a reflex that acts first.
function observe(s)
    settle_errand(s)
    if s.events.dead then
        review_death(s)
    end

    -- The ground stands until the hunt there fails or shows it too hard. A new level changes which grounds suit the
    -- character, so the leader or a solo bot looks again; mates hunt where the leader leads.
    local g = HUNT.ground
    if g ~= nil then
        if s.party ~= nil and not s.party.leader then
            if g.map ~= s.party.ground then
                HUNT.ground = nil
            end
        elseif s.events.levelup then
            log("level " .. s.level .. ": choose the ground again")
            HUNT.ground = nil
        elseif blocked({ kind = "hunt", map = g.map }) or hardness(s, g.map) > g.hard then
            HUNT.ground = nil
        end
    end

    -- Anywhere off the ship and its station the voyage is over, landed or not (a death on the deck sends the bot
    -- back to the town it left).
    local aboard = VOYAGE.aboard
    if aboard ~= nil then
        local f = aboard.ferry
        if os.time() - aboard.since > VOYAGE_LIMIT or (s.map ~= aboard.station and s.map ~= f.waiting and s.map ~= f.deck and s.map ~= f.cabin) then
            VOYAGE.aboard = nil
        end
    end

    -- Coming back to town ends a trip out; leaving a town ends its errands.
    local town = town_of(s.map)
    if town ~= nil then
        end_trip(s)
    end
    if UPKEEP.errand ~= nil and UPKEEP.errand.town ~= town then
        UPKEEP.errand = nil
    end
end

-- Reflexes cut into whatever the living bot is doing and leave it to go on afterwards.

local function survive_hp(s)
    if s.hp < s.max_hp * 0.5 then
        local id = pick_potion(s, "hp", s.max_hp - s.hp)
        if id ~= nil then
            return { kind = "use", item = id }, "survive.hp"
        end
    end
end

local function survive_mp(s)
    if s.mp < s.max_mp * 0.3 then
        local id = pick_potion(s, "mp", s.max_mp - s.mp)
        if id ~= nil then
            return { kind = "use", item = id }, "survive.mp"
        end
    end
end

-- Answer a mate's call to gather.
local function answer_rally(s)
    local rally = s.party ~= nil and s.party.rally or nil
    if rally ~= nil and not rally.mine and rally.map == s.map then
        if not near(s, rally.x, rally.y) then
            return { kind = "move", x = rally.x, y = rally.y }, "rally.go"
        end
        return { kind = "hold" }, "rally.hold"
    end
end

-- Keep buffs up; a party buff gathers the party first.
local function keep_buffs(s)
    local calling = false
    for id in pairs(s.skills) do
        local left = s.buffs[id] or 0
        local sk = skill(id)
        local cast = { kind = "cast", skill = id }
        if BUFFS[id] and sk ~= nil and left < 5 and s.mp > sk.mp + 10 and not blocked(cast) then
            if sk.party then
                return cast_party_buff(s, id)
            end
            return cast, "buff"
        end
        if BUFFS[id] and sk ~= nil and sk.party and left < 5 then
            calling = true
        end
    end
    local rally = s.party ~= nil and s.party.rally or nil
    if rally ~= nil and rally.mine and not calling then
        end_rally()
    end
end

-- Aboard a ship the bot waits until it lands, in the cabin once it sails: a Balrog may board the deck on the way. At
-- the station it boarded from, the voyage has not left yet and the bot goes on with what it was doing.
VOYAGE.when = function(s)
    return VOYAGE.aboard ~= nil and s.map ~= VOYAGE.aboard.station
end
VOYAGE.act = function(s)
    local f = VOYAGE.aboard.ferry
    if s.map == f.deck and walk(s, f.cabin) ~= nil then
        return walk(s, f.cabin), "voyage.cabin"
    end
    return { kind = "hold" }, "voyage.aboard"
end

-- Hunting is what the bot does once it has a ground: the errands of the town it comes through, the way back to town
-- when it runs short, the way to the ground, and the hunt there.
HUNT.when = function(s)
    return HUNT.ground ~= nil
end

UPKEEP.when = function(s)
    local errand = UPKEEP.errand
    return town_of(s.map) ~= nil and (errand == nil or not errand.over)
end
UPKEEP.act = function(s)
    return errands(s, town_of(s.map))
end

local BACK = { name = "back" }
BACK.when = function(s)
    return needs_town(s) ~= nil and town_of(s.map) == nil
end
BACK.act = function(s)
    local g = HUNT.ground
    return travel(s, g.town, "town." .. needs_town(s), g.town)
end

local GO = { name = "go" }
GO.when = function(s)
    return s.map ~= HUNT.ground.map
end
GO.act = function(s)
    local g = HUNT.ground
    return travel(s, g.map, "go", g.town)
end

local FIELD = { name = "field" }
FIELD.act = function(s)
    local g = HUNT.ground
    if s.events.empty then
        log("ground " .. g.map .. " empty")
    end
    if out_since == nil then
        out_since, out_worth = os.time(), s.meso + s.loot
    end
    local lo, hi = zone(g.map, s.party_index, s.party_size)
    local limits = { hp = 0.5, free_slots = 2 }
    if potion_count(s, "mp") > 0 then
        limits.mp = 0.3
    end
    if needs_projectiles(s) then
        limits.projectiles = 50
    end
    return {
        kind = "hunt",
        map = g.map,
        skills = attacks(s, g),
        zone = { lo, hi },
        ["until"] = limits,
    }, "hunt"
end

HUNT.children = { UPKEEP, BACK, GO, FIELD }

-- Deciding to hunt: the leader or a solo bot picks the ground; mates hunt where it leads. A chosen ground answers
-- nothing, and the tree goes on into the hunt.
local CHOOSE = { name = "choose" }
CHOOSE.act = function(s)
    if s.party ~= nil and not s.party.leader then
        if s.party.ground == 0 then
            return { kind = "hold" }, "party.wait"
        end
        HUNT.ground = find_ground(s, s.party.ground)
        if HUNT.ground == nil then
            return { kind = "hold" }, "party.unknown_ground"
        end
        return nil
    end
    HUNT.ground = choose_ground(s)
    if HUNT.ground == nil then
        return { kind = "hold" }, "no_ground"
    end
    if s.party ~= nil then
        lead_to(HUNT.ground.map)
    end
    return nil
end

-- The activity tree: Go descends it from the root on every decision (see `Brain.Decide`). A dead bot revives; a
-- living one keeps its reflexes over whatever it is doing: a voyage, the hunt on its ground, or choosing one.
tree = {
    name = "root",
    children = {
        {
            name = "revive",
            when = function(s) return s.dead end,
            act = function(s) return { kind = "revive" }, "dead" end,
        },
        {
            name = "alive",
            reflexes = { survive_hp, survive_mp, answer_rally, keep_buffs },
            children = { VOYAGE, HUNT, CHOOSE },
        },
    },
}
