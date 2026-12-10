-- The way back to the ground's town when the bot runs short of what it carries, out of town, as one travel order;
-- while that way has failed lately the bot holds where it is. A bot whose meso and loot buy no drink of what it is short
-- of hunts on without: town has nothing for it.

local bag = require("lib.bag")
local hunt = require("node.hunt")
local skills = require("lib.skills")
local travel = require("lib.travel")

local back = { name = "back" }

-- Whether the meso the bot has or gets for its loot buys a drink of HP or MP (stat) in the town of its ground.
local function affords(s, stat)
    local g = hunt.ground
    local pot = travel.drink(s, g, g.town, stat, travel.supply_way(s, g))
    return pot ~= nil and (s.meso + s.loot) * bag.SPEND >= math.max(bag.missing(s, stat) * pot.per, pot.price)
end

back.when = function(s)
    return town_of(s.map) == nil and bag.needs_town(s, affords) ~= nil
end

back.act = function(s)
    local g = hunt.ground
    local why = "town." .. bag.needs_town(s, affords)
    local order = { kind = "go", map = g.town, town = g.town, why = why, skills = skills.attacks(s, g) }
    if blocked(order) then
        return { kind = "hold" }, why .. ".stuck"
    end
    return order, why
end

return back
