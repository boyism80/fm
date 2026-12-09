-- On the deck once the ship sails: the bot walks into the cabin of a ship that has one, or waits on the deck when no
-- walk leads in (trains, flights and the genie have none).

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
