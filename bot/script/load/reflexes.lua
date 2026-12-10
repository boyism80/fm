-- Reflexes cut into whatever the living bot is doing and leave it to go on afterwards: potions and buffs.

local bag = require("lib.bag")
local skills = require("lib.skills")
local travel = require("lib.travel")
local hunt = require("node.hunt")

-- Drink toward the top of the band of HP or MP (stat) once under its drink line.
local function survive(stat)
    return function(s)
        local band = bag.band(s, stat)
        local now, max = s[stat], s["max_" .. stat]
        if now < max * band.low then
            local id = travel.sip(s, hunt.ground, stat, max * band.high - now)
            if id ~= nil then
                return { kind = "use", item = id }, "survive." .. stat
            end
        end
    end
end

return { survive("hp"), survive("mp"), skills.keep_up(skills.BUFFS, "buff") }
