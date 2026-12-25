-- Item name (String.wz/Etc.img.xml): 영혼의 보석

local coliseum = require("script/lib/ariant_coliseum")

return {
    on_item_gain = function(me, item_id)
        coliseum.show_score(me)
    end,

    on_item_lost = function(me, item_id)
        coliseum.show_score(me)
    end
}
