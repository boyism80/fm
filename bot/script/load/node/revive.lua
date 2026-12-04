-- A dead bot revives.

local revive = { name = "revive" }

revive.when = function(s)
    return s.dead
end

revive.act = function(s)
    return { kind = "revive" }, "dead"
end

return revive
