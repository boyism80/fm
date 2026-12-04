-- Hunting grounds the bot can reach and how well it would do on each.

local memory = require("lib.memory")
local skills = require("lib.skills")
local travel = require("lib.travel")

-- Seconds of hunting a ground choice is weighed over: a ground that takes t seconds to reach loses t of them. 20
-- minutes beat 10 minutes and 0.5 points a portal in the 8-minute comparison (docs/bot-history.ko.md 2026-12-03).
local HORIZON = 1200

local grounds_lib = {}

-- How well the bot does on a ground: the exp its swings earn there against the best ground it could pick (Go
-- weighs how often its attack lands and how much of a mob's HP it takes), the hits it takes, the element of its
-- best attack, and the deaths it had there.
local function score(s, g, top_yield)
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
    local sc = g.yield / top_yield * 30 - touch / s.max_hp * 50 + g.spawns * 0.2
    sc = sc - math.max(0, level_gap) * 2 - math.max(0, -level_gap - 5)
    if s.skills[skills.HEAL] ~= nil then
        sc = sc + g.undead * 20
    end
    for id in pairs(s.skills) do
        local sk = skill(id)
        if sk ~= nil and sk.attack and sk.elem ~= "" then
            sc = sc + (g.weak[sk.elem] or 0) * 10 - (g.immune[sk.elem] or 0) * 15
        end
    end
    sc = sc - memory.hardness(s, g.map) * 15
    local seconds
    if g.voyage ~= nil then
        local gate = travel.ferry_gate(g.voyage)
        local to_gate, way = travel.trip(s, s.map, gate, town_of(gate))
        local from_dock = travel.trip(s, g.voyage.dest, g.map, g.town, way and way.scroll)
        if to_gate == nil or from_dock == nil then
            return nil
        end
        local _, lands = sailing(g.voyage.line, to_gate)
        seconds = lands + from_dock
    else
        seconds = travel.trip(s, s.map, g.map, g.town)
        if seconds == nil then
            return nil
        end
    end
    return sc - g.yield / top_yield * 30 * math.min(seconds / HORIZON, 1)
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
    for _, f in ipairs(travel.FERRIES) do
        if s.level >= f.min_level and route(s.map, travel.ferry_gate(f)) ~= nil then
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

-- The ground the bot scores best, with how hard it was when chosen.
function grounds_lib.choose(s)
    local list, top_yield = candidates(s), 0
    for _, g in ipairs(list) do
        top_yield = math.max(top_yield, g.yield)
    end
    local best, best_score = nil, nil
    for _, g in ipairs(list) do
        local sc = score(s, g, top_yield)
        if sc ~= nil and (best_score == nil or sc > best_score) then
            best, best_score = g, sc
        end
    end
    if best ~= nil then
        best.hard = memory.hardness(s, best.map)
        log(string.format("ground %d lv%.1f yield %.2f/%.2f score %.1f", best.map, best.level, best.yield, top_yield,
            best_score))
    end
    return best
end

-- The ground on map `map`, as the bot would see it.
function grounds_lib.find(s, map)
    for _, g in ipairs(grounds(0, 300, s.map)) do
        if g.map == map then
            return g
        end
    end
    return nil
end

return grounds_lib
