-- Item name (String.wz/Cash.img.xml): 브론즈 메소주머니

local meso_bag = require("script/lib/meso_bag")

return {
    on_cash = function(me, item_id)
        return meso_bag.use(me, item_id)
    end,
}
