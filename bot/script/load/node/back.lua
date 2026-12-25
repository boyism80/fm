local bag = require("lib.bag")
local hunt = require("node.hunt")
local travel = require("lib.travel")

local back = { name = "back" }

local function affords(s, stat)
    local g = hunt.ground
    return g.needs[stat] ~= nil and bag.lasts(travel.there(s, g), g.needs) > 0
end

back.when = function(s)
    return town_of(s.map) == nil and bag.needs_town(s, affords) ~= nil
end

back.act = function(s)
    local g = hunt.ground
    local why = "town." .. bag.needs_town(s, affords)
    local order = { kind = "go", map = g.town, town = g.town, why = why }
    if blocked(order) then
        return { kind = "hold" }, why .. ".stuck"
    end
    return order, why
end

return back
