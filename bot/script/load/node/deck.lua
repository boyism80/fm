local travel = require("lib.travel")

local deck = { name = "deck" }

deck.when = function(s)
    return s.map == travel.aboard.ferry.deck
end

deck.act = function(s)
    local cabin = travel.aboard.ferry.cabin
    if cabin == nil then
        return travel.landing(s)
    end
    local step = travel.walk(s, cabin)
    if step == nil then
        return travel.landing(s)
    end
    return step, "voyage.cabin"
end

return deck
