local M = {}

-- The sponges' die1 (8820009 to 8820013) covers the resting statues in solid white from 1080 to 1440 ms.
local WHITE_OUT_MS = 1260

function M.mobs_by_id(map)
    local by_id = {}
    if map == nil then
        return by_id
    end
    for _, mob in pairs(map:mobs()) do
        local id = mob:id()
        if by_id[id] == nil then
            by_id[id] = mob
        end
    end
    return by_id
end

-- The death of a sponge draws every statue waking, and the next statues show as it ends.
function M.advance_sponge(sponge, map, x, y, next_sponge_id, stages)
    local mobs = M.mobs_by_id(map)
    local next_sponge = map:spawn_mob(next_sponge_id, x, y, MobSpawnType.Revive, sponge:oid())
    if next_sponge == nil then
        return
    end

    local markers = {}
    for _, stage in ipairs(stages) do
        local part = map:spawn_mob(stage.part, x, y, MobSpawnType.Revive, sponge:oid())
        if part ~= nil then
            part:parent(next_sponge)
        end
        markers[#markers + 1] = mobs[stage.marker]
    end

    sleep(WHITE_OUT_MS)
    for _, marker in ipairs(markers) do
        marker:kill(MobDieAnimation.Disappear)
    end
end

function M.clear_map_after(map, delay_ms)
    sleep(delay_ms or 3000)
    if map == nil then
        return
    end
    map:kill_all_mobs(MobDieAnimation.FadeOut)
end

return M
