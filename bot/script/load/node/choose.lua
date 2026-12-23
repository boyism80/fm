-- Deciding to hunt: the leader or a solo bot picks the ground; mates hunt where it leads. A chosen ground answers
-- nothing, and the tree goes on into the hunt.

local grounds = require("lib.grounds")
local hunt = require("node.hunt")

local choose = { name = "choose" }

choose.act = function(s)
    if s.party ~= nil and not s.party.leader then
        if s.party.ground == 0 then
            return { kind = "hold" }, "party.wait"
        end
        hunt.ground = grounds.find(s, s.party.ground)
        if hunt.ground == nil then
            return { kind = "hold" }, "party.unknown_ground"
        end
        claim(hunt.ground.map, hunt.ground.pace, hunt.ground.potions)
        return nil
    end
    hunt.ground = grounds.choose(s)
    if hunt.ground == nil then
        return { kind = "hold" }, "no_ground"
    end
    claim(hunt.ground.map, hunt.ground.pace, hunt.ground.potions)
    if s.party ~= nil then
        lead_to(hunt.ground.map)
    end
    return nil
end

return choose
