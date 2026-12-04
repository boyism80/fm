-- How the bot goes from map to map: walking, taxis, return scrolls and ships, and what each way costs it in seconds.
-- The ship the bot boarded is kept here, as boarding and landing are steps of the way.

local bag = require("lib.bag")
local memory = require("lib.memory")

local TAXI_TALK = 5       -- seconds the talk with a taxi driver takes
local BOARDING = 10       -- seconds from the gate to the boarding clerk's last word: the walk across the station and the talk
local SCROLL_USE = 1      -- seconds reading a return scroll and the warp take
local MESO_RATE = 5       -- meso a second a bot earns hunting before its own trips tell (measured 2026-12-03)
local VOYAGE_LIMIT = 1500 -- seconds a voyage may take before the bot stops waiting for it
-- Drivers who ask first what the bot wants, and the line of that menu that leads to their list of towns.
local TAXI_MENU = { [1002000] = 2 }

local travel = {
    aboard = nil, -- the ship the bot boarded, the station it boarded at, since when, and when it lands
}

-- Ships a player knows: the line whose timetable they keep, who sells the ticket (and which line of its list), who
-- lets the bot board, the tickets below and from level 30, and where the ship lands.
travel.FERRIES = {
    { line = "Boats", seller = 1032007, boarder = 1032008, tickets = { 4031044, 4031045 }, min_level = 15, waiting = 101000301, deck = 200090010, cabin = 200090011, dest = 200000100 },
    { line = "Boats", seller = 2012000, seller_option = 1, usher = 2012006, usher_option = 1, boarder = 2012001, tickets = { 4031046, 4031047 }, min_level = 0, waiting = 200000112, deck = 200090000, cabin = 200090001, dest = 101000300 },
}

-- What it costs at the shops to fill what the bot carries out from nothing: two nearest-town scrolls, its supply of
-- the potion it carries most of for HP and for MP (or the one it last carried), and its arrows.
local function restock(s)
    local total = 2 * (price(bag.NEAREST_TOWN_SCROLL) or 0)
    for _, stat in ipairs({ "hp", "mp" }) do
        local most = nil
        for _, p in ipairs(bag.potions(s, stat)) do
            if price(p.id) ~= nil and (most == nil or p.n > most.n) then
                most = p
            end
        end
        if most ~= nil then
            memory.carries[stat] = most.id
        end
        if memory.carries[stat] ~= nil then
            total = total + memory.supply[stat] * price(memory.carries[stat])
        end
    end
    if s.ranged and s.weapon_type ~= 47 then
        for id, n in pairs(s.items) do
            if n > 0 and bag.shoots(s, id) and price(id) ~= nil then
                total = total + memory.supply.projectiles * price(id)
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
    if memory.earned.seconds > 0 then
        rate = memory.earned.worth / memory.earned.seconds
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
function travel.ferry_gate(f)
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
            local seconds = after and SCROLL_USE + money_time(s, price(id) or item(id).price) + after
            if seconds ~= nil and (best == nil or seconds < best) then
                best, how = seconds, { scroll = id }
            end
        end
    end
    return best, how
end

-- The ship that takes the bot from where it is toward map `to`, when the walk does not reach it.
local function ferry_to(s, to)
    for _, f in ipairs(travel.FERRIES) do
        if s.level >= f.min_level and route(s.map, travel.ferry_gate(f)) ~= nil and route(f.dest, to) ~= nil then
            return f
        end
    end
    return nil
end

-- The map a nearest-town scroll takes the bot to, when it is out of town and carries one.
local function scroll_home(s)
    if town_of(s.map) ~= nil or bag.count(s, bag.NEAREST_TOWN_SCROLL) == 0 then
        return nil
    end
    return return_map(s.map)
end

-- The next portal of the walk to map `to`, unless no walk leads there or that portal failed lately; with the
-- number of portals the walk takes.
function travel.walk(s, to)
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
        travel.aboard = { ferry = f, station = at, since = os.time(), lands = os.time() + lands }
    end
    return talk, via
end

-- One step toward map `to` of town `dest_town` by the quickest way the bot has: a return scroll, a taxi, or a portal
-- on the walk; a ship when none leads there, and a nearest-town scroll out when nothing does. Nil when no way leads
-- there. A travel order asks this for each step.
function travel.step(s, to, why, dest_town)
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
function travel.landing()
    return { kind = "hold", seconds = math.max(travel.aboard.lands - os.time(), 1) }, "voyage.aboard"
end

-- Anywhere off the ship and its station the voyage is over, landed or not (a death on the deck sends the bot back to
-- the town it left).
function travel.observe(s)
    local aboard = travel.aboard
    if aboard == nil then
        return
    end
    local f = aboard.ferry
    if os.time() - aboard.since > VOYAGE_LIMIT or (s.map ~= aboard.station and s.map ~= f.waiting and s.map ~= f.deck and s.map ~= f.cabin) then
        travel.aboard = nil
    end
end

return travel
