-- Mob name (String.wz/Mob.img.xml): 스콜피언

local coliseum = require("script/lib/ariant_coliseum")

return {
    on_mob_die = function(mob, attacker, map)
        if map == nil or attacker == nil then
            return
        end
        coliseum.drop_arena_item(mob, map)
    end
}
