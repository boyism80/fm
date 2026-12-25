local hunt = require("node.hunt")
local travel = require("lib.travel")

local ration = { name = "ration" }

ration.when = function(s)
    return travel.ration(s, hunt.ground) ~= nil
end

ration.act = function(s)
    local town = travel.ration(s, hunt.ground)
    local order = { kind = "go", map = town, town = town, why = "town.ration" }
    if blocked(order) then
        return { kind = "hold" }, "town.ration.stuck"
    end
    return order, "town.ration"
end

return ration
