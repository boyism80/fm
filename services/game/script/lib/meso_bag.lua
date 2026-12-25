local FAIL_PERCENT = 10
local MAX_MESO = 2147483647

local M = {}

function M.use(me, item_id)
    local most = item_wz(item_id):meso()
    if me:meso() > MAX_MESO - most then
        me:message("메소를 더 가질 수 없어 사용할 수 없습니다.", Msg.PinkText)
        return false
    end
    if math.random(1, 100) <= FAIL_PERCENT then
        me:meso_bag_failed()
        return true
    end
    local meso = math.random(1, most)
    if me:exchange({}, { meso = meso }) ~= ExchangeResult.OK then
        return false
    end
    me:meso_bag_opened(meso)
    return true
end

return M
