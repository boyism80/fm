-- Mob name (String.wz/Mob.img.xml): 핑크빈

local pinkbean = require("script/lib/pinkbean")

return {
    on_revive = function(mob, map, x, y, revives)
        mob:revive(revives, x, y)
        local chair = pinkbean.mobs_by_id(map)[8820000]
        if chair ~= nil then
            chair:kill(MobDieAnimation.FadeOut)
        end
    end
}
