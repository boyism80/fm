-- Reactor name (Reactor.wz/2008007.img.xml): 레버

local PLAYED_STATE = 1

local TRAPS = {
    [920010910] = {
        lever1 = { "trap1" },
        lever2 = { "trap2" },
        lever3 = { "trap3" },
        lever4 = { "trap4" },
        lever5 = { "trap5" },
        lever6 = { "trap6" },
        lever7 = { "trap7" },
    },
    [920010920] = {
        lever1 = { "trap1" },
        lever2 = { "trap2" },
        lever3 = { "trap3" },
        lever4 = { "trap4" },
        lever5 = { "trap5", "trap7" },
        lever6 = { "trap6", "trap8" },
    },
    [920010930] = {
        lever1 = { "trap1", "trap2" },
        lever2 = { "trap3", "trap4" },
        lever3 = { "trap5", "trap7" },
        lever4 = { "trap6", "trap8" },
        lever5 = { "trap9", "trap10" },
        lever6 = { "trap11", "trap12" },
    },
}

return {
    on_state = function(reactor)
        local map = reactor:map()
        local levers = TRAPS[map:wz():id()]
        if levers == nil then
            return
        end
        for _, trap in ipairs(levers[reactor:name()] or {}) do
            map:play_object_state(trap, PLAYED_STATE)
        end
    end
}
