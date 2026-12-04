-- The way back to the ground's town when the bot runs short of what it carries, out of town.

local bag = require("lib.bag")
local travel = require("lib.travel")
local hunt = require("node.hunt")

local back = { name = "back" }

back.when = function(s)
    return bag.needs_town(s) ~= nil and town_of(s.map) == nil
end

back.act = function(s)
    local g = hunt.ground
    return travel.go(s, g.town, "town." .. bag.needs_town(s), g.town)
end

return back
