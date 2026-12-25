-- State machine (old/scripts/event/ZakumBattle.js): 자쿰 원정대

local ex = require("script/lib/expedition")

local GROUP = "zakum_battle"
local EXIT_MAP = 211042300
local ALTAR_MAP = 280030000
local GATE_REACTOR = 2118002
local ZAKUM_FINAL = 8800002
local MINUTE_MS = 60000
local CLOSE_MS = 5 * MINUTE_MS
local SCRIPT = "script/state_machine/zakum_battle.lua"

local PHASE = {
    WAITING = "waiting",
    BATTLE = "battle",
    CLEARED = "cleared",
    CLOSED = "closed",
}

local function gate_closed()
    local group = state_machine(GROUP)
    if group == nil then
        return false
    end
    local summoned = 0
    for _, sm in ipairs(group:machines()) do
        local phase = sm:get_property("phase")
        if phase == PHASE.BATTLE or phase == PHASE.CLEARED then
            summoned = summoned + 1
        end
    end
    return summoned >= ex.BOSS.zakum.max_battles
end

return {
    gate_closed = gate_closed,

    sync_gate = function(map)
        local gate = map:reactor(GATE_REACTOR)
        if gate == nil then
            return
        end
        if gate_closed() then
            gate:hit(1)
        else
            gate:hit(0)
        end
    end,

    summon = function(sm)
        sm:set_property("phase", PHASE.BATTLE)
        sm:stop_timer()
        run_on_map(EXIT_MAP, SCRIPT, "sync_gate")
    end,

    on_init = function(group)
        group:min_players(1)
        group:max_machines(nil)
        group:exit_map(EXIT_MAP)
    end,

    on_create = function(sm)
        sm:set_property("phase", PHASE.WAITING)
        return { ALTAR_MAP }
    end,

    on_start = function(sm)
        sm:start_timer(CLOSE_MS)
    end,

    on_player_enter = function(sm, player)
        local function on_arrive(player)
            ex.stamp(player, "zakum")
        end
        player:map(sm:map(ALTAR_MAP), { callback = on_arrive })
    end,

    on_changed_map = function(sm, player, template_id)
        local phase = sm:get_property("phase")
        if phase == PHASE.BATTLE then
            return
        end
        local left = sm:time_left()
        if left == 0 then
            left = CLOSE_MS
        end
        player:show_altar_time(math.ceil(left / MINUTE_MS), phase == PHASE.CLEARED)
    end,

    on_mob_die = function(sm, mob)
        if mob:id() ~= ZAKUM_FINAL or sm:get_property("phase") ~= PHASE.BATTLE then
            return
        end
        sm:set_property("phase", PHASE.CLEARED)
        sm:restart_timer(CLOSE_MS)
        for _, player in ipairs(sm:players()) do
            player:show_altar_time(CLOSE_MS / MINUTE_MS, true)
        end
    end,

    on_scheduled_timeout = function(sm)
        for _, player in ipairs(sm:players()) do
            player:show_altar_time(0)
        end
        sm:finish(EXIT_MAP)
    end,

    on_finish = function(sm)
        sm:set_property("phase", PHASE.CLOSED)
        run_on_map(EXIT_MAP, SCRIPT, "sync_gate")
    end,
}
