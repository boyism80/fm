local event_npc = require("script/lib/event_npc")

local M = {}

local EVENT = {
    npc = 9330018,
    map = 104000000,
    x = 3450,
    y = 450,
    opened = "리스항구에 노점상 주인 오씨가 한정 상점을 열었습니다.",
    ended = "리스항구의 한정 상점이 문을 닫았습니다.",
}

-- Each row is { item, price, count }: count is what one character can trade a day, and a negative price is what the shop pays.
M.GOODS = {
    { item = 2000004, price = 3000, count = 10 },
    { item = 2000005, price = 7000, count = 5 },
    { item = 2050004, price = 400, count = 20 },
    { item = 4000018, price = -30, count = 100 },
    { item = 4001126, price = -100, count = 50 },
}

function M.start(minutes)
    if #M.GOODS == 0 then
        return false, "한정 상점에 넣을 물건이 아직 정해지지 않았습니다."
    end
    if not event_npc.start(EVENT, minutes) then
        return false, "이 채널에서 한정 상점이 이미 열려 있습니다."
    end
    return true
end

function M.stop()
    return event_npc.stop(EVENT)
end

function M.opened_at(map)
    return map:template_id() == EVENT.map
end

return M
