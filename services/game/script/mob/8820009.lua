-- Mob name (String.wz/Mob.img.xml): set0 투명몹

local pinkbean = require("script/lib/pinkbean")

return {
    on_revive = function(mob, map, x, y, revives)
        pinkbean.advance_sponge(mob, map, x, y, 8820010, {
            { marker = 8820020, part = 8820003 },
        })
    end
}
