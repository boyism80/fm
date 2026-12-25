local event_npc = require("script/lib/event_npc")
local party_quest = require("script/lib/party_quest")

local M = {}

local EVENT = {
    npc = 9000019,
    map = 104000000,
    x = 3700,
    y = 220,
    opened = "리스항구에 가위바위보 운영자가 나타났습니다.",
    ended = "리스항구의 가위바위보 이벤트가 끝났습니다. 받은 증명서는 폴, 쟝, 마틴, 토니에게 가져가 주세요.",
}

M.FEE = 1000

-- CERTIFICATES[n] is given for n wins in a row.
M.CERTIFICATES = { 4031332, 4031333, 4031334, 4031335, 4031336, 4031337, 4031338, 4031339, 4031340, 4031341 }

-- REWARDS[n] is what one certificate for n wins in a row is exchanged for, as the reward of me:exchange.
M.REWARDS = {
    { item = { [2000002] = 5 } },
    { item = { [2000002] = 15 } },
    { item = { [2000004] = 3 } },
    { item = { [2000005] = 3 } },
    { item = { [2000005] = 8 } },
    { item = { [2000005] = 15 } },
    { item = { [2000005] = 30 } },
    { item = { [2000005] = 60 } },
    { item = { [2000005] = 100 } },
    { item = { [2000005] = 100, [2049100] = 1 } },
}

function M.start(minutes)
    return event_npc.start(EVENT, minutes)
end

function M.stop()
    return event_npc.stop(EVENT)
end

local function exchangeable(me)
    local wins = {}
    for n, certificate in ipairs(M.CERTIFICATES) do
        if M.REWARDS[n] ~= nil and party_quest.item_count(me, certificate) > 0 then
            table.insert(wins, n)
        end
    end
    return wins
end

function M.can_exchange(me)
    return #exchangeable(me) > 0
end

local function describe(reward)
    local lines = {}
    if reward.meso ~= nil then
        table.insert(lines, string.format("#b%d 메소#k", reward.meso))
    end
    for item, count in pairs(reward.item or {}) do
        table.insert(lines, string.format("#i%d# #b#t%d# %d개#k", item, item, count))
    end
    return table.concat(lines, "\r\n")
end

function M.exchange(me, npc)
    local wins = exchangeable(me)
    local names = {}
    for i, n in ipairs(wins) do
        names[i] = string.format("#t%d# (%d장)", M.CERTIFICATES[n], party_quest.item_count(me, M.CERTIFICATES[n]))
    end
    local sel = me:dialog_list(npc, "우와, 가위바위보에서 이겼구나! 어떤 증명서를 바꿔 줄까?\r\n", names)
    if sel == nil then
        return
    end
    local n = wins[sel]
    local certificate = M.CERTIFICATES[n]
    local reward = M.REWARDS[n]
    if not me:dialog_yes_no(npc, string.format("#b#t%d##k 1장을 아래 상품으로 바꿔 줄게. 바꿀래?\r\n\r\n%s", certificate, describe(reward))) then
        return
    end
    local result = me:exchange({ item = { [certificate] = 1 } }, reward)
    if result == ExchangeResult.OK then
        me:dialog(npc, "여기 있어! 다음에도 또 이겨서 와~")
        return
    end
    if result == ExchangeResult.LackCost then
        me:dialog(npc, "어라? 증명서가 없는걸.")
        return
    end
    me:dialog(npc, "인벤토리에 빈 칸이 없는 것 같아. 자리를 비우고 다시 와 줘.")
end

return M
