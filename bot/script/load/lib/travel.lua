-- How the bot goes from map to map: walking, taxis, return scrolls and ships, and what each way costs it in seconds.
-- The ship the bot boarded is kept here, as boarding and landing are steps of the way.

local bag = require("lib.bag")
local memory = require("lib.memory")

local TAXI_TALK = 5       -- seconds the talk with a taxi driver takes
local BOARDING = 10       -- seconds from the gate to the boarding clerk's last word: the walk across the station and the talk
local SCROLL_USE = 1      -- seconds reading a return scroll and the warp take
local VOYAGE_LIMIT = 1500 -- seconds a voyage may take before the bot stops waiting for it
-- Drivers who ask first what the bot wants, and the line of that menu that leads to their list of towns.
local TAXI_MENU = { [1002000] = 2 }

local travel = {
    aboard = nil, -- the ship the bot boarded, the station it boarded at, since when, and when it lands
}

-- Seconds of hunting the bot plans for: a ground choice is weighed over them, a ground that takes t seconds to reach
-- losing t of them, and its meso pays for the potions it uses up over them. 20 minutes beat 10 minutes and 0.5 points
-- a portal in the 8-minute comparison (docs/bot-history.ko.md 2026-12-03).
travel.HORIZON = 1200

-- The towns Spinel sells her world tour in.
local TOUR_STANDS = { 100000000, 101000000, 102000000, 103000000, 104000000, 200000000, 211000000, 220000000, 240000000, 250000000, 260000000 }

-- Where a passage back lands a character the server keeps no place for: Henesys.
local HOME = 100000000

-- Ways between lands a player knows. A ship has the line whose timetable they keep, who sells the ticket (and which line
-- of its list), who lets the bot board, the tickets below and from level 30, and where the ship lands. The others leave
-- when the bot asks: whom it asks (boarder) and which line of its list (option), or the portal behind a door it enters;
-- the maps the way starts from (stands); the fare; and for one that is not there at once, the seconds it takes from the
-- asking, with the maps it waits and rides in. One that keeps the place the bot left (keeps) has a way back there
-- (back).
travel.FERRIES = {
    { line = "Boats", seller = 1032007, boarder = 1032008, tickets = { 4031044, 4031045 }, min_level = 15, waiting = 101000301, deck = 200090010, cabin = 200090011, dest = 200000100 },
    { line = "Boats", seller = 2012000, seller_option = 1, usher = 2012006, usher_option = 1, boarder = 2012001, tickets = { 4031046, 4031047 }, min_level = 0, waiting = 200000112, deck = 200090000, cabin = 200090001, dest = 101000300 },
    { line = "Trains", seller = 2012000, seller_option = 2, usher = 2012006, usher_option = 2, boarder = 2012013, tickets = { 4031073, 4031074 }, min_level = 0, waiting = 200000122, deck = 200090100, dest = 220000110 },
    { line = "Trains", seller = 2040000, boarder = 2041000, tickets = { 4031073, 4031074 }, min_level = 0, waiting = 220000111, deck = 200090110, dest = 200000121 },
    { line = "Flight", seller = 2012000, seller_option = 3, usher = 2012006, usher_option = 3, boarder = 2012021, tickets = { 4031330, 4031331 }, min_level = 0, waiting = 200000132, deck = 200090200, dest = 240000100 },
    { line = "Flight", seller = 2082000, boarder = 2082001, tickets = { 4031044, 4031045 }, min_level = 0, waiting = 240000111, deck = 200090210, dest = 200000100 },
    { line = "Geenie", seller = 2012000, seller_option = 4, usher = 2012006, usher_option = 5, boarder = 2012025, tickets = { 4031575, 4031576 }, min_level = 0, waiting = 200000152, deck = 200090400, dest = 260000100 },
    { line = "Geenie", seller = 2102002, boarder = 2102000, tickets = { 4031044, 4031045 }, min_level = 0, waiting = 260000110, deck = 200090410, dest = 200000100 },
    { line = "Crane", boarder = 2090005, option = 1, stands = { 200000141 }, fare = 6000, seconds = 60, deck = 200090300, min_level = 0, dest = 250000100 },
    { line = "Crane", boarder = 2090005, option = 1, stands = { 250000100 }, fare = 6000, seconds = 60, deck = 200090310, min_level = 0, dest = 200000100 },
    { line = "Herb Town", boarder = 2090005, option = 2, stands = { 250000100 }, fare = 1500, min_level = 0, dest = 251000000 },
    { line = "Herb Town", boarder = 2090005, stands = { 251000000 }, fare = 1500, min_level = 0, dest = 250000100 },
    { line = "Dolphin", boarder = 2060009, option = 2, stands = { 230000000 }, fare = 10000, min_level = 0, dest = 251000100 },
    { line = "Dolphin", boarder = 2093004, option = 1, stands = { 251000100 }, fare = 10000, min_level = 0, dest = 230000000 },
    { line = "Elevator", portal = "in00", door = "elevator", stands = { 222020200 }, fare = 0, seconds = 110, waiting = 222020210, deck = 222020211, min_level = 0, dest = 222020100 },
    { line = "Elevator", portal = "in00", door = "elevator", stands = { 222020100 }, fare = 0, seconds = 110, waiting = 222020110, deck = 222020111, min_level = 0, dest = 222020200 },
    { line = "Florina", boarder = 1002002, option = 1, stands = { 104000000 }, fare = 1500, keeps = true, min_level = 0, dest = 110000000 },
    { line = "Florina", boarder = 2010005, option = 1, stands = { 200000000 }, fare = 1500, keeps = true, min_level = 0, dest = 110000000 },
    { line = "Florina", boarder = 2040048, option = 1, stands = { 220000000 }, fare = 1500, keeps = true, min_level = 0, dest = 110000000 },
    { line = "Florina", boarder = 1081001, stands = { 110000000 }, fare = 0, back = true, min_level = 0, dest = HOME },
    { line = "World Tour", boarder = 9000020, option = 1, stands = TOUR_STANDS, fare = 3000, keeps = true, min_level = 0, dest = 500000000 },
    { line = "World Tour", boarder = 9000020, option = 2, stands = TOUR_STANDS, fare = 3000, keeps = true, min_level = 0, dest = 740000000 },
    { line = "World Tour", boarder = 9000020, option = 6, stands = TOUR_STANDS, fare = 3000, keeps = true, min_level = 0, dest = 701000000 },
    { line = "World Tour", boarder = 9000020, option = 1, stands = { 500000000, 740000000, 701000000 }, fare = 0, back = true, min_level = 0, dest = HOME },
}

-- How long the way from ground g to its town and back takes (by a return scroll the bot carries, or over land).
function travel.supply_way(s, g)
    return (travel.trip(s, g.map, g.town, g.town) or 0) + (travel.trip(s, g.town, g.map, g.town) or 0)
end

-- What one point of HP or MP of a potion costs the bot in seconds of hunting, all of: the way from the ground to its
-- town and back (way, travel.supply_way), which each meso of potions brings that much sooner, as a trip out lasts as
-- long as the potions the bot puts its outlay into hold (bag.outlay, one potion at least); its price at what a meso is
-- worth to the bot (memory.meso_time); and the refill. The bot drinks as it strikes and walks (Action.anytime), but the
-- client lets one item use through every USE_GAP seconds, so a potion that fills little keeps the bot under its drink
-- line, where the next blow could kill it, for more of them: that time costs it what hunting does.
local function point_time(pot, way, outlay)
    local per = pot.price / pot.gain
    return way * per / math.max(outlay, pot.price) + per * memory.meso_time + USE_GAP / pot.gain
end

-- The potion of list whose point costs the bot least (point_time), and what it costs; nil for an empty list.
local function cheapest(s, list, way)
    local outlay = bag.outlay(s)
    local best, best_time = nil, nil
    for _, pot in ipairs(list) do
        local t = point_time(pot, way, outlay)
        if best == nil or t < best_time or (t == best_time and pot.gain > best.gain) then
            best, best_time = pot, t
        end
    end
    return best, best_time
end

-- The potion of the shops of town the bot drinks for HP or MP (stat) on a ground so far from it (way), and what one
-- point of it costs the bot there.
function travel.drink(s, town, stat, way)
    return cheapest(s, bag.sold(s, town, stat), way)
end

-- The potions the bot may drink for HP or MP (stat) on a ground so far from town (way), each with what one point of it
-- costs the bot there (point_time), cheapest first: those the shops of town sell (`sold`), and of the others those it
-- carries enough of for the hunt it plans (travel.HORIZON) at `rate` points a second, as one that runs out sooner
-- leaves the hunt to the shop's. A potion that costs more a point and fills no more than another is none of them: it
-- neither costs less nor holds the bot up better.
function travel.drinks(s, town, stat, way, rate)
    local outlay = bag.outlay(s)
    local list, seen = {}, {}
    for _, pot in ipairs(bag.sold(s, town, stat)) do
        seen[pot.id] = true
        list[#list + 1] = { pot = pot, time = point_time(pot, way, outlay), sold = true }
    end
    for _, pot in ipairs(bag.potions(s, stat)) do
        if not seen[pot.id] and pot.n * pot.gain >= rate * travel.HORIZON then
            list[#list + 1] = { pot = pot, time = point_time(pot, way, outlay) }
        end
    end
    table.sort(list, function(p, q)
        return p.time < q.time or p.time == q.time and p.pot.gain > q.pot.gain
    end)
    local kept, most = {}, 0
    for _, o in ipairs(list) do
        if o.pot.gain > most then
            kept[#kept + 1], most = o, o.pot.gain
        end
    end
    return kept
end

-- The bot as it will be on ground g, under the hardest blows of its mobs.
function travel.there(s, g)
    return setmetatable({ danger = g.hit, danger_mp = g.mp_hit }, { __index = s })
end

-- What the bot's hunting on ground g takes of the potions of `town`, for HP and for MP (bag.lasts): the one it drinks,
-- and how much a second, as its trips out there spent it or else as the forecast has it. It buys the potion the ground
-- was weighed with (g.buys) where town sells it, else the one whose point costs least there, and drinks those of
-- g.drinks first (`drinks`). One that town does not sell is none of it.
function travel.needs(s, g, town)
    local there, way = travel.there(s, g), travel.supply_way(s, g)
    local needs = {}
    for _, stat in ipairs({ "hp", "mp" }) do
        local pot = nil
        for _, p in ipairs(bag.sold(there, town, stat)) do
            if g.buys ~= nil and p.id == g.buys[stat] then
                pot = p
            end
        end
        pot = pot or travel.drink(there, town, stat, way)
        if pot ~= nil then
            needs[stat] = {
                pot = pot,
                rate = memory.use_rate(g.map, stat) or g[stat .. "_use"],
                drinks = g.drinks ~= nil and g.drinks[stat] or {}
            }
        end
    end
    return needs
end

-- The potion the bot carries that it drinks now for `missing` HP or MP (stat), on its way to ground g or hunting there:
-- the one the ground was weighed with, then the one it buys for it (g.drinks), while it has any, or one it carries that
-- fills as much for less a point, as how fast that one fills set what the blows there cost (recovery.deaths in Go),
-- else the one whose point costs least; before it has a ground, the one that fills the most.
function travel.sip(s, g, stat, missing)
    if g ~= nil and g.drinks ~= nil then
        local list = bag.potions(s, stat, missing)
        for _, id in ipairs(g.drinks[stat]) do
            if bag.count(s, id) > 0 then
                -- One that fills as much a drink for less a point goes first (bag.drunk).
                local best = nil
                for _, p in ipairs(list) do
                    if p.id == id then
                        best = p
                    end
                end
                for _, p in ipairs(list) do
                    if best ~= nil and p.gain >= best.gain and p.per < best.per then
                        best = p
                    end
                end
                return best and best.id or id
            end
        end
    end
    local list = bag.potions(s, stat, missing)
    if g ~= nil then
        local best = cheapest(s, list, travel.supply_way(s, g))
        return best and best.id
    end
    local best = nil
    for _, pot in ipairs(list) do
        if best == nil or pot.gain > best.gain then
            best = pot
        end
    end
    return best and best.id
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

-- Where the walk from map `from` to a ship ends: its boarding clerk, or the usher who takes the bot to the clerk's
-- platform; of the maps another way starts from, the one of the shortest walk. Nil when no walk leads there.
function travel.ferry_gate(f, from)
    local best, fewest = nil, nil
    for _, map in ipairs(f.stands or { npc_map(f.usher or f.boarder) }) do
        local portal, steps = route(from, map)
        if portal ~= nil and (best == nil or steps < fewest) then
            best, fewest = map, steps
        end
    end
    return best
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
    local ride = to_cab + TAXI_TALK + from_town + cab.fare * memory.meso_time
    if walk ~= nil and walk <= ride then
        return walk
    end
    return ride, cab
end

-- How long the way from map `from` to map `to` takes, and how the bot goes there: over land, or by a return scroll
-- the bot carries, read at `from`, and the way over land from the scroll's town. Nil means walking. A fare or a
-- scroll costs the seconds of hunting its price is worth to the bot (memory.meso_time). `spent` is
-- a scroll an earlier leg of the same way reads, one fewer to read here.
function travel.trip(s, from, to, dest_town, spent)
    local best, cab = overland(s, from, to, dest_town)
    local how = cab and { cab = cab } or nil
    for id, n in pairs(s.items) do
        if id == spent then
            n = n - 1
        end
        local town = n > 0 and scroll_town(id, from) or nil
        if town ~= nil and not blocked({ kind = "scroll", map = from, item = id }) then
            local after = overland(s, town, to, dest_town)
            local price = price(id) or item(id).price
            local seconds = after and SCROLL_USE + price * memory.meso_time + after
            if seconds ~= nil and (best == nil or seconds < best) then
                best, how = seconds, { scroll = id }
            end
        end
    end
    return best, how
end

-- When way f, asked `clock` seconds from now, lands: a ship by its timetable. A fare costs the seconds of hunting its
-- price is worth to the bot. A door stands open for part of the round of its lift, there and back: the wait for it
-- is half that round. A run that crosses by the map command waits for none.
local function lands_at(f, clock)
    if FERRY_WARP then
        return clock
    end
    if f.fare == nil then
        local _, lands = sailing(f.line, clock)
        return lands
    end
    return clock + TAXI_TALK + (f.seconds or 0) * (f.door and 2 or 1) + f.fare * memory.meso_time
end

-- The voyages `on` with f after them, which the bot sets out to from the last dock, or from map `from` before the first:
-- the seconds until it lands (lands), and the return scroll the way to the first gate reads (scroll). Nil when no walk
-- leads to its gate.
local function sail(s, on, f, from)
    local at = #on > 0 and on[#on].dest or from
    local gate = travel.ferry_gate(f, at)
    if gate == nil then
        return nil
    end
    local walk, way = travel.trip(s, at, gate, town_of(gate), on.scroll)
    if walk == nil then
        return nil
    end
    local voyages = { unpack(on) }
    voyages[#voyages + 1] = f
    voyages.scroll = #on == 0 and way and way.scroll or on.scroll
    voyages.lands = lands_at(f, (on.lands or 0) + walk)
    return voyages
end

-- The lands over the sea from map `from`, each as the ships the bot takes there one after another (Victoria Island to
-- Ludibrium changes at Orbis), by those that land it there the soonest; the soonest land comes first. One the walk from
-- a land before leads to is none, and a way back leads only where the voyages before it left from.
function travel.lands(s, from)
    local list, open = {}, {}
    local function reached(dest)
        local by_walk = route(from, dest) ~= nil
        for _, on in ipairs(list) do
            by_walk = by_walk or route(on[#on].dest, dest) ~= nil
        end
        return by_walk
    end
    local on = {}
    while on ~= nil do
        for _, f in ipairs(travel.FERRIES) do
            local goes = s.level >= f.min_level and s.meso >= (f.fare or 0)
            for _, g in ipairs(on) do
                goes = goes and not (f.back and g.line == f.line)
            end
            local voyages = goes and not reached(f.dest) and sail(s, on, f, from)
            if voyages then
                open[#open + 1] = voyages
            end
        end
        table.sort(open, function(p, q) return p.lands < q.lands end)
        repeat
            on = table.remove(open, 1)
        until on == nil or not reached(on[#on].dest)
        list[#list + 1] = on
    end
    return list
end

-- The ships the bot takes one after another from map `from` to the land of map `to`, when the walk does not reach
-- it. Nil when none does.
function travel.voyages(s, from, to)
    for _, voyages in ipairs(travel.lands(s, from)) do
        if route(voyages[#voyages].dest, to) ~= nil then
            return voyages
        end
    end
    return nil
end

-- How long the voyages take the bot from where it is to map `to` of town `dest_town`, with the way from the last dock.
-- Nil when no walk leads there.
function travel.voyage_seconds(s, voyages, to, dest_town)
    local from_dock = travel.trip(s, voyages[#voyages].dest, to, dest_town, voyages.scroll)
    return from_dock and voyages.lands + from_dock
end

-- How long the way from where the bot is to map `to` of town `dest_town` takes: over land or by a scroll
-- (travel.trip), else by the ships that reach its land (travel.voyage_seconds). Nil when none leads there.
function travel.seconds(s, to, dest_town)
    local seconds = travel.trip(s, s.map, to, dest_town)
    if seconds ~= nil then
        return seconds
    end
    local voyages = travel.voyages(s, s.map, to)
    return voyages and travel.voyage_seconds(s, voyages, to, dest_town)
end

-- The ship that takes the bot from where it is toward map `to`, when the walk does not reach it.
local function ferry_to(s, to)
    local voyages = travel.voyages(s, s.map, to)
    return voyages and voyages[1]
end

-- The map a nearest-town scroll takes the bot to, when it is out of town and carries one.
local function scroll_home(s)
    if town_of(s.map) ~= nil or bag.count(s, bag.NEAREST_TOWN_SCROLL) == 0 then
        return nil
    end
    return return_map(s.map)
end

-- The next way out of the walk to map `to`, a portal or the NPC of a gate to talk to, unless no walk leads there or
-- that way failed lately; with the number of ways out the walk takes.
function travel.walk(s, to)
    local portal, steps, npc = route(s.map, to)
    if portal == nil then
        return nil
    end
    local step = { kind = "portal", map = s.map, portal = portal }
    if npc ~= nil then
        step = { kind = "talk", map = s.map, npc = npc }
    end
    if blocked(step) then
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
        local step = travel.walk(s, cab.map)
        if step == nil then
            return nil
        end
        return step, why .. ".to_taxi"
    end
    return go, why .. ".taxi"
end

-- A ship toward map `to`: buy the ticket of the bot's level at the seller, have the usher take the bot to the
-- platform where the station has one, then board at the clerk; the bot then waits aboard until the ship lands. The
-- way to a ship's gate takes whatever the bot has, so a voyage and a trip call each other.
local function voyage(s, to, why)
    local f = ferry_to(s, to)
    if f == nil then
        return nil
    end
    -- A run that does not wait out ships walks to the gate and crosses by the map command there.
    local gate = travel.ferry_gate(f, s.map)
    if (FERRY_WARP or f.fare ~= nil) and s.map ~= gate then
        return travel.step(s, gate, why .. ".gate", town_of(gate))
    end
    if f.keeps then
        for _, g in ipairs(travel.FERRIES) do
            if g.back and g.line == f.line then
                g.dest = s.map
            end
        end
    end
    if FERRY_WARP then
        return { kind = "warp", map = f.dest }, why .. ".warp"
    end
    if f.fare ~= nil then
        local ask = { kind = "talk", npc = f.boarder, count = f.option }
        if f.portal ~= nil then
            ask = { kind = "portal", map = s.map, portal = f.portal }
        end
        if blocked(ask) or f.door ~= nil and not door_open(f.door) then
            return { kind = "hold" }, why .. ".wait"
        end
        if f.deck ~= nil then
            travel.aboard = { ferry = f, station = s.map, since = s.now, lands = s.now + TAXI_TALK + f.seconds }
        end
        return ask, why .. ".board"
    end
    local ticket = s.level < 30 and f.tickets[1] or f.tickets[2]
    local talk, via
    if bag.count(s, ticket) == 0 then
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
        return travel.step(s, at, via, town_of(at))
    end
    if talk.npc == f.boarder then
        -- A player knows the timetable: the clerk takes tickets for a while after the ship docks, and the bot waits
        -- at the gate until the clerk will still take its ticket when the talk ends.
        local opens, lands = sailing(f.line, BOARDING)
        if opens > 0 then
            return { kind = "hold", seconds = opens }, via .. ".dock"
        end
        travel.aboard = { ferry = f, station = at, since = s.now, lands = s.now + lands }
    end
    return talk, via
end

-- One step toward map `to` of town `dest_town` by the quickest way the bot has: a return scroll, a taxi, or a portal
-- on the walk; a ship when none leads there, and a nearest-town scroll out when nothing does. Nil when no way leads
-- there. A travel order asks this for each step.
function travel.step(s, to, why, dest_town)
    -- A run that measures hunting (TRAVEL_WARP) takes every trip by the map command.
    if TRAVEL_WARP and s.map ~= to then
        return { kind = "warp", map = to }, why .. ".warp"
    end
    dest_town = dest_town or town_of(to)
    local _, how = travel.trip(s, s.map, to, dest_town)
    if how ~= nil and how.scroll ~= nil then
        return { kind = "scroll", map = s.map, item = how.scroll }, why .. ".scroll"
    end
    if how ~= nil and how.cab ~= nil then
        local act, via = ride(s, to, dest_town, why)
        if act ~= nil then
            return act, via
        end
    end
    local step = travel.walk(s, to)
    if step ~= nil then
        return step, why .. ".walk"
    end
    local act, via = voyage(s, to, why)
    if act ~= nil then
        return act, via
    end
    if scroll_home(s) ~= nil then
        return { kind = "scroll", map = s.map, item = bag.NEAREST_TOWN_SCROLL }, why .. ".scroll_out"
    end
    return nil
end

-- One step toward map `to`, the way `travel.step` finds; with no way there the bot holds where it is.
function travel.go(s, to, why, dest_town)
    local act, via = travel.step(s, to, why, dest_town)
    if act == nil then
        return { kind = "hold" }, why .. ".stuck"
    end
    return act, via
end

-- The wait aboard until the ship lands, which the timetable told the bot as it boarded.
function travel.landing(s)
    return { kind = "hold", seconds = math.max(travel.aboard.lands - s.now, 1) }, "voyage.aboard"
end

-- Anywhere off the ship and its station the voyage is over, landed or not (a death on the deck sends the bot back to
-- the town it left).
function travel.observe(s)
    local aboard = travel.aboard
    if aboard == nil then
        return
    end
    local f = aboard.ferry
    if s.now - aboard.since > VOYAGE_LIMIT or (s.map ~= aboard.station and s.map ~= f.waiting and s.map ~= f.deck and s.map ~= f.cabin) then
        travel.aboard = nil
    end
end

-- The town the bot hunting on ground g goes to for what a shop sells only so many of a day (bag.rations), and those
-- goods there: the town whose goods save more meso on the potion g's town sells, as seconds of hunting
-- (memory.meso_time), than the trip there and back takes. A good whose purchase failed lately counts for nothing. Nil
-- when none is worth the trip, and while the bot is in such a town, whose errands buy them (upkeep).
function travel.ration(s, g)
    if g == nil or g.town == nil or memory.meso_time <= 0 then
        return nil
    end
    local here = town_of(s.map)
    local there, needs = travel.there(s, g), travel.needs(s, g, g.town)
    local best, best_gain, goods = nil, 0, nil
    for _, town in ipairs(rationed()) do
        if town == here then
            return nil
        end
        local saved, list = 0, {}
        for _, r in ipairs(bag.rations(there, town, needs)) do
            if not blocked({ kind = "buy", npc = r.npc, item = r.id }) then
                saved = saved + r.saved
                list[#list + 1] = r
            end
        end
        local trip = travel.seconds(s, town, town)
        local gain = trip ~= nil and saved * memory.meso_time - 2 * trip or 0
        if gain > best_gain then
            best, best_gain, goods = town, gain, list
        end
    end
    return best, goods
end

return travel
