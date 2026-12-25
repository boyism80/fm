-- Reactor name (Reactor.wz/2709000.img.xml): 핑크빈 파워업

local KIRSTON = 2141000
-- Beyond the Ruins (3522) ends once Pink Bean wakes, which its record quest 7402 shows.
local BEYOND_THE_RUINS = 3522
local AWAKENED = 7402

return {
    on_reactor = function(reactor)
        local map = reactor:map()
        if map == nil then
            return
        end
        -- Every statue is drawn from one point, which is where the map has the resting ones.
        map:spawn_mob(8820008, 5, -46)

        for _, ch in pairs(map:characters()) do
            local quest = ch:quest(BEYOND_THE_RUINS)
            if quest ~= nil and quest:started() then
                local awakened = ch:quest(AWAKENED)
                if awakened:started() then
                    awakened:record("1")
                else
                    awakened:start(KIRSTON, "1")
                end
                ch:show_quest_completion(BEYOND_THE_RUINS)
            end
        end
    end
}
