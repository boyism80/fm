local hunt = require("node.hunt")

local go = { name = "go" }

go.when = function(s)
    return s.map ~= hunt.ground.map
end

go.act = function(s)
    local g = hunt.ground
    local order = { kind = "go", map = g.map, town = g.town, why = "go" }
    if blocked(order) then
        return { kind = "hold" }, "go.stuck"
    end
    return order, "go"
end

return go
