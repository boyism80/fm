-- Aboard, out of the Balrog's way: the bot waits until the ship lands.

local travel = require("lib.travel")

local aboard = { name = "aboard" }

aboard.act = function(s)
    return travel.landing(s)
end

return aboard
