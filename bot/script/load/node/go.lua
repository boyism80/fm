-- The way to the ground.

local travel = require("lib.travel")
local hunt = require("node.hunt")

local go = { name = "go" }

go.when = function(s)
    return s.map ~= hunt.ground.map
end

go.act = function(s)
    local g = hunt.ground
    return travel.go(s, g.map, "go", g.town)
end

return go
