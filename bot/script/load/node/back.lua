-- The way back to the ground's town when the bot runs short of what it carries, out of town, as one travel order;
-- while that way has failed lately the bot holds where it is.

local bag = require("lib.bag")
local hunt = require("node.hunt")
local skills = require("lib.skills")

local back = { name = "back" }

back.when = function(s)
    return bag.needs_town(s) ~= nil and town_of(s.map) == nil
end

back.act = function(s)
    local g = hunt.ground
    local why = "town." .. bag.needs_town(s)
    local order = { kind = "go", map = g.town, town = g.town, why = why, skills = skills.attacks(s, g) }
    if blocked(order) then
        return { kind = "hold" }, why .. ".stuck"
    end
    return order, why
end

return back
