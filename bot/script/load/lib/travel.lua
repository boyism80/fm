local bag = require("lib.bag")
local memory = require("lib.memory")

local TAXI_TALK = 5
local BOARDING = 10
local SCROLL_USE = 1
local VOYAGE_LIMIT = 1500
local TAXI_MENU = { [1002000] = 2 }

local travel = {
    aboard = nil,
}

travel.HORIZON = 1200

local TOUR_STANDS = { 100000000, 101000000, 102000000, 103000000, 104000000, 200000000, 211000000, 220000000, 240000000, 250000000, 260000000 }

local HOME = 100000000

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
    { line = "World Tour", boarder = 9000020, option = 3, stands = TOUR_STANDS, fare = 3000, keeps = true, min_level = 0, dest = 800000000 },
    { line = "World Tour", boarder = 9000020, option = 4, stands = TOUR_STANDS, fare = 3000, keeps = true, min_level = 0, dest = 701000000 },
    { line = "World Tour", boarder = 9000020, option = 1, stands = { 500000000, 740000000, 800000000, 701000000 }, fare = 0, back = true, min_level = 0, dest = HOME },
}

function travel.supply_way(s, g)
    return (travel.trip(s, g.map, g.town, g.town) or 0) + (travel.trip(s, g.town, g.map, g.town) or 0)
end

local function point_time(pot, way, outlay)
    local per = pot.price / pot.gain
    return way * per / math.max(outlay, pot.price) + per * memory.meso_time + USE_GAP / pot.gain
end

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

function travel.drink(s, town, stat, way)
    return cheapest(s, bag.sold(s, town, stat), way)
end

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

function travel.there(s, g)
    return setmetatable({ danger = g.hit, danger_mp = g.mp_hit }, { __index = s })
end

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

function travel.sip(s, g, stat, missing)
    if g ~= nil and g.drinks ~= nil then
        local list = bag.potions(s, stat, missing)
        for _, id in ipairs(g.drinks[stat]) do
            if bag.count(s, id) > 0 then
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

function travel.voyages(s, from, to)
    for _, voyages in ipairs(travel.lands(s, from)) do
        if route(voyages[#voyages].dest, to) ~= nil then
            return voyages
        end
    end
    return nil
end

function travel.voyage_seconds(s, voyages, to, dest_town)
    local from_dock = travel.trip(s, voyages[#voyages].dest, to, dest_town, voyages.scroll)
    return from_dock and voyages.lands + from_dock
end

function travel.seconds(s, to, dest_town)
    local seconds = travel.trip(s, s.map, to, dest_town)
    if seconds ~= nil then
        return seconds
    end
    local voyages = travel.voyages(s, s.map, to)
    return voyages and travel.voyage_seconds(s, voyages, to, dest_town)
end

local function ferry_to(s, to)
    local voyages = travel.voyages(s, s.map, to)
    return voyages and voyages[1]
end

local function scroll_home(s)
    if town_of(s.map) ~= nil or bag.count(s, bag.NEAREST_TOWN_SCROLL) == 0 then
        return nil
    end
    return return_map(s.map)
end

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

local function voyage(s, to, why)
    local f = ferry_to(s, to)
    if f == nil then
        return nil
    end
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
        local opens, lands = sailing(f.line, BOARDING)
        if opens > 0 then
            return { kind = "hold", seconds = opens }, via .. ".dock"
        end
        travel.aboard = { ferry = f, station = at, since = s.now, lands = s.now + lands }
    end
    return talk, via
end

function travel.step(s, to, why, dest_town)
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

function travel.go(s, to, why, dest_town)
    local act, via = travel.step(s, to, why, dest_town)
    if act == nil then
        return { kind = "hold" }, why .. ".stuck"
    end
    return act, via
end

function travel.landing(s)
    return { kind = "hold", seconds = math.max(travel.aboard.lands - s.now, 1) }, "voyage.aboard"
end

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
