local M = {}

local SCRIPT = "script/lib/event_npc.lua"
local MINUTE_MS = 60 * 1000

function M.find(map, id)
    for _, npc in pairs(map:npcs()) do
        if npc:id() == id then
            return npc
        end
    end
    return nil
end

function M.place(map, id, x, y, minutes, opened, ended)
    if M.find(map, id) ~= nil then
        return false
    end
    local npc = map:spawn_npc(id, x, y)
    if minutes > 0 then
        npc:leave_after(minutes * MINUTE_MS, ended)
        opened = string.format("%s 앞으로 %d분 동안 머뭅니다.", opened, minutes)
    end
    channel_notice(opened)
    return true
end

function M.remove(map, id, ended)
    local npc = M.find(map, id)
    if npc == nil then
        return false
    end
    map:remove_npc(npc)
    channel_notice(ended)
    return true
end

-- An event is { npc, map, x, y, opened, ended }; the NPC stays until stop, or for the given minutes if they are over 0.
function M.start(event, minutes)
    local ok, placed = run_on_map(event.map, SCRIPT, "place", event.npc, event.x, event.y, minutes, event.opened,
        event.ended)
    return ok and placed
end

function M.stop(event)
    local ok, removed = run_on_map(event.map, SCRIPT, "remove", event.npc, event.ended)
    return ok and removed
end

return M
