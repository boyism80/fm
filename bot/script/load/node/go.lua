-- The way to the ground, as one travel order; while that way has failed lately the bot holds where it is.

local hunt = require("node.hunt")
local skills = require("lib.skills")

local go = { name = "go" }

go.when = function(s)
    return s.map ~= hunt.ground.map
end

go.act = function(s)
    local g = hunt.ground
    local order = { kind = "go", map = g.map, town = g.town, why = "go", skills = skills.attacks(s, g) }
    if blocked(order) then
        return { kind = "hold" }, "go.stuck"
    end
    return order, "go"
end

return go
