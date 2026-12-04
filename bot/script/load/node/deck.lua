-- On the deck once the ship sails: the bot walks into the cabin, or waits there when no walk leads in.

local travel = require("lib.travel")

local deck = { name = "deck" }

deck.when = function(s)
    return s.map == travel.aboard.ferry.deck
end

deck.act = function(s)
    local step = travel.walk(s, travel.aboard.ferry.cabin)
    if step == nil then
        return travel.landing()
    end
    return step, "voyage.cabin"
end

return deck
