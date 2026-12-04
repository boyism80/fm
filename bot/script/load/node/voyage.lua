-- Aboard a ship the bot waits until it lands, in the cabin once it sails: a Balrog may board the deck on the way. At
-- the station it boarded from, the voyage has not left yet and the bot goes on with what it was doing. Its children
-- are put together in brain.lua.

local travel = require("lib.travel")

local voyage = { name = "voyage" }

voyage.when = function(s)
    return travel.aboard ~= nil and s.map ~= travel.aboard.station
end

return voyage
