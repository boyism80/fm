local carnival_rank = require("script/lib/carnival_rank")
local pq = require("script/lib/party_quest")

local M = {}

local HALL_MAP = 980010000
local KING_MAP = 980010010
local EXIT_MAP = 980010020
local ARIANT = 260000000
local LOCATION = "ARIANT_COLISEUM"
local TODAY = "ariant_coliseum_today"
local PLACE = "ariant_coliseum_place"
local POINTS = "ariant_coliseum_points"
local RANKING_QUEST = 1300

local STONE = 2270002
local BOMB = 2100067
local JEWEL = 4031868
local STONE_COUNT = 50
local BOMB_COUNT = 5
local STRONG_FIST = 2022266
local WIND_WINGS = 2022267
local DIZZY_SKULL = 2022268
local BARRIER = 2022269
local ARENA_ITEMS = { STRONG_FIST, WIND_WINGS, DIZZY_SKULL, BARRIER }
local ARENA_ITEM_PROB = 10

local MIN_LEVEL = 21
local MAX_LEVEL = 30
local DAILY_LIMIT = 5
local MIN_JEWELS = 5
local MAX_PAID_JEWELS = 26
local JEWEL_EXP = 225
local PLACE_POINTS = { 3, 2 }
local OTHER_PLACE_POINTS = 1

M.GROUP = "ariant_coliseum"
M.HALL_MAP = HALL_MAP
M.KING_MAP = KING_MAP
M.EXIT_MAP = EXIT_MAP
M.MIN_PLAYERS = 2
M.MAX_PLAYERS = 6
M.MIN_JEWELS = MIN_JEWELS
M.CHAIR = 3010018
M.CHAIR_POINTS = 200

M.PHASE = {
    BATTLE = "battle",
    RESULT = "result",
}

M.ROOMS = {
    { name = "첫번째 투기장", entrance = 980010100, arena = 980010101 },
    { name = "두번째 투기장", entrance = 980010200, arena = 980010201 },
    { name = "세번째 투기장", entrance = 980010300, arena = 980010301 },
}

function M.room(sm)
    return M.ROOMS[tonumber(sm:id())]
end

-- A room without a phase yet still waits for players, also before its on_create hook has run.
function M.started(sm)
    return sm:get_property("phase") ~= ""
end

function M.jewels(me)
    return pq.item_count(me, JEWEL)
end

function M.points(me)
    return me:records():get(POINTS)
end

function M.set_points(me, points)
    me:records():set(POINTS, points)
end

function M.refusal(me)
    if pq.is_gm(me) then
        return nil
    end
    if me:level() < MIN_LEVEL or me:level() > MAX_LEVEL then
        return string.format("투기대회에는 레벨 %d에서 %d 사이의 용사만 참가할 수 있다네.", MIN_LEVEL, MAX_LEVEL)
    end
    if me:records():get(TODAY) >= DAILY_LIMIT then
        return string.format("자네는 오늘 이미 %d번이나 겨루지 않았나. 푹 쉬고 내일 다시 오게.", DAILY_LIMIT)
    end
    if me:empty_slots(InventoryType.Use) < 2 or me:empty_slots(InventoryType.Etc) < 1 then
        return "속성의 돌과 보석을 담을 자리가 없군. 소비 창을 2칸, 기타 창을 1칸 비우고 다시 오게."
    end
    return nil
end

function M.visit(me)
    me:save_location(LOCATION)
    me:map(HALL_MAP, 0)
end

local function clear_items(me)
    pq.remove_all(STONE, me)
    pq.remove_all(BOMB, me)
    pq.remove_all(JEWEL, me)
end

function M.go_home(me)
    clear_items(me)
    local map_id = me:saved_location(LOCATION) or ARIANT
    me:clear_saved_location(LOCATION)
    me:map(map_id, 0)
end

function M.wait_in_room(me)
    clear_items(me)
    me:records():remove(PLACE)
end

function M.start_battle(me)
    me:records():add(TODAY, 1, { daily = true })
    me:try_party_quest(RANKING_QUEST)
    me:exchange({}, { item = { [STONE] = STONE_COUNT, [BOMB] = BOMB_COUNT } })
    me:message("전갈의 체력을 줄인 다음 속성의 돌을 사용해 영혼의 보석을 모으세요!")
end

function M.give_stones(me)
    if pq.has_item(me, STONE) then
        return false
    end
    return me:exchange({}, { item = { [STONE] = STONE_COUNT } }) == ExchangeResult.OK
end

function M.take_bombs(me)
    pq.remove_all(BOMB, me)
end

function M.drop_arena_item(mob, map)
    if math.random(100) > ARENA_ITEM_PROB then
        return
    end
    map:spawn_item(ARENA_ITEMS[math.random(#ARENA_ITEMS)], 1, { mob:position() })
end

function M.show_score(me)
    if me:state_machine() == nil then
        return
    end
    me:map():show_arena_scores({ [me:name()] = M.jewels(me) })
end

function M.give_up(me)
    carnival_rank.settle(me, RANKING_QUEST, "gvup")
end

-- Equal scores share a place, and a shared first place is a draw.
function M.rank(players)
    local scores = {}
    for i, player in ipairs(players) do
        scores[i] = M.jewels(player)
    end
    for i, player in ipairs(players) do
        local place = 1
        local equals = 0
        for _, score in ipairs(scores) do
            if score > scores[i] then
                place = place + 1
            elseif score == scores[i] then
                equals = equals + 1
            end
        end
        player:records():set(PLACE, place)
        local result = "lose"
        if place == 1 and equals == 1 then
            result = "vic"
        elseif place == 1 then
            result = "draw"
        end
        carnival_rank.settle(player, RANKING_QUEST, result)
    end
end

-- Without a place the player died in the arena: the jewels still pay EXP, but no points.
function M.sell_jewels(me)
    local count = M.jewels(me)
    local exp = math.min(count, MAX_PAID_JEWELS) * JEWEL_EXP
    if me:exchange({ item = { [JEWEL] = count } }, { exp = exp }) ~= ExchangeResult.OK then
        return nil
    end
    local place = me:records():get(PLACE)
    if place == 0 then
        return 0
    end
    local points = PLACE_POINTS[place] or OTHER_PLACE_POINTS
    me:records():remove(PLACE)
    me:records():add(POINTS, points)
    return points
end

function M.buy_chair(me)
    local result = me:exchange({}, { item = { [M.CHAIR] = 1 } })
    if result ~= ExchangeResult.OK then
        return false
    end
    me:records():add(POINTS, -M.CHAIR_POINTS)
    return true
end

return M
