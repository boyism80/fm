local coliseum = require("script/lib/ariant_coliseum")

return {
    on_enter = function(me)
        me:play_portal_sound()
        me:map(coliseum.EXIT_MAP, 0)
    end
}
