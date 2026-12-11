-- The way back to the ground's town when the bot runs short of what it carries, out of town, as one travel order;
-- while that way has failed lately the bot holds where it is. A bot that has nothing to buy what it is short of with
-- hunts on without: town has nothing for it.

local bag = require("lib.bag")
local hunt = require("node.hunt")
local travel = require("lib.travel")

local back = { name = "back" }

-- Whether the town of its ground sells the bot HP or MP (stat), and what it has lasts past the drinks it keeps to get
-- back to town on (bag.lasts).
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
