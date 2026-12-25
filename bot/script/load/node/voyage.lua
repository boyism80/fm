local travel = require("lib.travel")

local voyage = { name = "voyage" }

voyage.when = function(s)
    return travel.aboard ~= nil and s.map ~= travel.aboard.station
end

return voyage
