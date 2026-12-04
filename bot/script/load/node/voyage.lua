-- Aboard a ship the bot waits until it lands, in the cabin once it sails: a Balrog may board the deck on the way. At
-- the station it boarded from, the voyage has not left yet and the bot goes on with what it was doing.

local travel = require("lib.travel")

local voyage = { name = "voyage" }

voyage.when = function(s)
    return travel.aboard ~= nil and s.map ~= travel.aboard.station
end

voyage.act = function(s)
    local f = travel.aboard.ferry
    if s.map == f.deck then
        local step = travel.walk(s, f.cabin)
        if step ~= nil then
            return step, "voyage.cabin"
        end
    end
    return { kind = "hold" }, "voyage.aboard"
end

return voyage
