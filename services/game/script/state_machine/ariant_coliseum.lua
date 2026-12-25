-- State machine: 아리안트 투기대회

local coliseum = require("script/lib/ariant_coliseum")
local pq = require("script/lib/party_quest")

local PHASE = coliseum.PHASE
local WAITING_MS = 300000
local BATTLE_MS = 480000
local RESULT_MS = 10000

local function show_scores(sm)
    local scores = {}
    for _, player in ipairs(sm:players()) do
        scores[player:name()] = coliseum.jewels(player)
    end
    sm:map(coliseum.room(sm).arena):show_arena_scores(scores)
end

local function close(sm)
    sm:set_property("phase", PHASE.RESULT)
    local arena = sm:map(coliseum.room(sm).arena)
    arena:set_respawn(false)
    arena:kill_all_mobs()
    show_scores(sm)
    arena:show_arena_result()
    coliseum.rank(sm:players())
    for _, player in ipairs(sm:players()) do
        coliseum.take_bombs(player)
    end
    sm:message("투기대회가 끝났습니다. 잠시 후 왕의 방으로 이동합니다.")
    sm:restart_timer(RESULT_MS)
end

return {
    on_init = function(group)
        group:min_players(1)
        group:max_machines(#coliseum.ROOMS)
        group:exit_map(coliseum.HALL_MAP)
    end,

    on_create = function(sm)
        local room = coliseum.room(sm)
        return { room.entrance, room.arena }
    end,

    on_player_enter = function(sm, player)
        if coliseum.started(sm) or #sm:players() > coliseum.MAX_PLAYERS then
            player:message("투기장이 이미 시작되었거나 자리가 없습니다.", Msg.PinkText)
            sm:unregister(player)
            return
        end
        local function on_arrive(player)
            coliseum.wait_in_room(player)
        end
        player:map(sm:map(coliseum.room(sm).entrance), 0, { callback = on_arrive })
        sm:message(player:name() .. "님이 투기장에 들어왔습니다.")
    end,

    on_start = function(sm)
        sm:start_timer(WAITING_MS)
    end,

    on_open = function(sm, player)
        local players = sm:players()
        if coliseum.started(sm) or players[1]:id() ~= player:id() then
            return
        end
        if #players < coliseum.MIN_PLAYERS and not pq.is_gm(player) then
            return
        end
        sm:set_property("phase", PHASE.BATTLE)
        sm:restart_timer(BATTLE_MS)
        local function on_arrive(player)
            coliseum.start_battle(player)
        end
        for _, p in ipairs(players) do
            p:map(sm:map(coliseum.room(sm).arena), 0, { callback = on_arrive })
        end
    end,

    on_changed_map = function(sm, player, map_id)
        if map_id == coliseum.room(sm).arena then
            show_scores(sm)
        end
    end,

    on_player_leave = function(sm, player, reason)
        if sm:get_property("phase") ~= PHASE.BATTLE then
            return
        end
        coliseum.give_up(player)
        sm:message(player:name() .. "님이 투기장을 떠났습니다.", Msg.PinkText)
        if #sm:players() == 1 then
            close(sm)
        end
    end,

    on_scheduled_timeout = function(sm)
        if not coliseum.started(sm) then
            sm:message("5분 동안 시작하지 않아 투기장이 닫혔습니다.", Msg.PinkText)
            sm:finish(coliseum.HALL_MAP)
            return
        end
        if sm:get_property("phase") == PHASE.BATTLE then
            close(sm)
            return
        end
        sm:finish(coliseum.KING_MAP)
    end,
}
