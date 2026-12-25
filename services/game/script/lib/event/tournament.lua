-- Channel event game (String.wz/Map.img.xml 109070000 help0): 메이플배 미니게임 최강전

local M = {}

local SCRIPT = "script/lib/event/tournament.lua"
local TOURNAMENT_MAP = 109070000
local TABLE_SIZE = 32
local REST_MS = 30000
-- The clients show the round for this long before the server starts the match.
local OPENING_MS = 10000
-- The clients close the room of a finished match by themselves ten seconds later.
local CLOSING_MS = 11000
local MATCH_MS = 600000
local PRIZE_STAY_MS = 300000
local GAMES = {
    ["오목"] = { kind = "omok", piece = 0 },
    ["짝맞추기"] = { kind = "match_card", piece = 1 },
}
local EXITS = { "out00", "out01", "out02" }
local PODIUMS = {
    { portal = "out01", x = 420, y = -911 },
    { portal = "out02", x = 30, y = -894 },
}

M.MAPS = { TOURNAMENT_MAP }
M.ENTRY = "sp"
M.MAX_PLAYERS = 32
M.RULES = { "skill", "trade" }
M.USAGE = "TOURNAMENT <오목|짝맞추기> <1등 상품번호[:개수]> <2등 상품번호[:개수]>"

local function parse_prize(text)
    local item, count = string.match(text or "", "^(%d+):?(%d*)$")
    count = tonumber(count) or 1
    if item == nil or item_wz(tonumber(item)) == nil or count < 1 then
        return nil
    end
    return string.format("%s:%d", item, count)
end

function M.settings(args)
    if GAMES[args[2]] == nil then
        return nil, "사용법: /일정이벤트 " .. M.USAGE
    end
    if args[3] == nil or args[4] == nil then
        return nil, "상품이 설정되지 않았습니다. 사용법: /일정이벤트 " .. M.USAGE
    end
    local first = parse_prize(args[3])
    local second = parse_prize(args[4])
    if first == nil or second == nil then
        return nil, "상품 설정에 실패하였습니다. 아이템 번호를 다시 확인하세요."
    end
    return { game = args[2], prize1 = first, prize2 = second }
end

local function find(map, id)
    for _, player in pairs(map:characters()) do
        if player:id() == id then
            return player
        end
    end
    return nil
end

local function notice(sm, text)
    for _, player in pairs(sm:map(TOURNAMENT_MAP):characters()) do
        player:message(text, Msg.Notice)
    end
end

local function show_clock(sm, ms)
    for _, player in pairs(sm:map(TOURNAMENT_MAP):characters()) do
        player:clock(ms / 1000)
    end
    sm:set_property("clock_until", tostring(now() + ms / 1000))
end

local function round_name(left)
    if left == 2 then
        return "결승"
    end
    if left == 4 then
        return "준결승"
    end
    return left .. "강"
end

local function name(sm, id)
    return sm:get_property("name:" .. id)
end

local function prize(sm, place)
    local item, count = string.match(sm:get_property("prize" .. place), "^(%d+):(%d+)$")
    return tonumber(item), tonumber(count)
end

-- The players left in a round are kept by the size of the round, in the order of the table; 0 is an empty place.
local function set_players(sm, left, players)
    sm:set_property("left", tostring(left))
    sm:set_property("players:" .. left, table.concat(players, ","))
end

local function players_of(sm, left)
    local players = {}
    for id in string.gmatch(sm:get_property("players:" .. left), "%d+") do
        players[#players + 1] = tonumber(id)
    end
    return players
end

local function left_players(sm)
    return tonumber(sm:get_property("left"))
end

-- A tournament that starts with fewer than 32 players puts each of them alone in the rounds before.
local function show_table(sm)
    local start = tonumber(sm:get_property("start"))
    local rounds = {}
    local names = {}
    local left = TABLE_SIZE
    while left >= left_players(sm) do
        local column = {}
        if left > start then
            for row = 1, left do
                column[row] = 0
            end
            for place, id in ipairs(players_of(sm, start)) do
                column[(place - 1) * left / start + 1] = id
            end
        else
            column = players_of(sm, left)
        end
        for _, id in ipairs(column) do
            names[id] = name(sm, id)
        end
        rounds[#rounds + 1] = column
        left = left / 2
    end
    names[0] = nil
    sm:map(TOURNAMENT_MAP):show_tournament_table(rounds, names)
end

local function rest(sm)
    show_table(sm)
    show_clock(sm, REST_MS)
    notice(sm, string.format("[미니게임최강전] 30초 뒤 %s 경기를 시작합니다. 열어 둔 창을 모두 닫아 주세요.", round_name(left_players(sm))))
    sm:after("tournament", REST_MS, "on_tournament_round")
end

function M.prepare(sm)
    for _, portal in ipairs(EXITS) do
        sm:map(TOURNAMENT_MAP):portal(portal):script("event_running")
    end
end

local function refuse_start(sm)
    for _, player in pairs(sm:map(TOURNAMENT_MAP):characters()) do
        if player:role() >= ROLE.Admin then
            player:tournament_refused("players")
        end
    end
    notice(sm, "유저가 부족하여 시작할 수 없습니다.")
    sm:call_hook("on_cancel")
end

function M.start(sm)
    local ids = {}
    for _, player in ipairs(sm:players()) do
        if player:map() ~= nil and player:map():template_id() == TOURNAMENT_MAP then
            table.insert(ids, math.random(#ids + 1), player:id())
            sm:set_property("name:" .. player:id(), player:name())
        end
    end
    if #ids < 2 then
        refuse_start(sm)
        return
    end
    local size = 2
    while size < #ids do
        size = size * 2
    end
    local places = {}
    for pair = 1, size / 2 do
        places[pair * 2 - 1] = ids[pair]
        places[pair * 2] = ids[size / 2 + pair] or 0
    end
    sm:set_property("start", tostring(size))
    set_players(sm, size, places)
    sm:map(TOURNAMENT_MAP):show_tournament_prize(prize(sm, 1), (prize(sm, 2)))
    rest(sm)
end

-- Map side: these run on the map's own actor through run_on_map.

-- Answers "seated", or the id of the player who goes on without a match, 0 if neither of them can play.
function M.seat(map, first_id, second_id, game, left, pair)
    local first = find(map, first_id)
    local second = find(map, second_id)
    local first_ready = first ~= nil and first:can_seat()
    local second_ready = second ~= nil and second:can_seat()
    if first_ready and second_ready then
        map:seat_match(first, second, GAMES[game].kind, GAMES[game].piece, left, pair)
        return "seated"
    end
    if first_ready then
        return tostring(first_id)
    end
    if second_ready then
        return tostring(second_id)
    end
    return "0"
end

function M.start_matches(map)
    map:start_matches()
end

function M.draw_matches(map)
    map:draw_matches()
end

function M.award(map, id, place, item, count)
    local player = find(map, id)
    if player == nil then
        return
    end
    local podium = PODIUMS[place]
    player:map(map, podium.portal)
    local prize = map:spawn_item(item, count, { podium.x, podium.y }, player)
    if prize ~= nil then
        prize:keep_for_owner(PRIZE_STAY_MS)
    end
    player:message(string.format("%d등 상품이 시상대 위에 있습니다. 5분 안에 주워 가세요.", place), Msg.Notice)
end

local function on_map(func, ...)
    local ok, result = run_on_map(TOURNAMENT_MAP, SCRIPT, func, ...)
    if not ok then
        return nil
    end
    return result
end

local function finish(sm, champion, second)
    sm:set_property("phase", "finished")
    for _, rule in ipairs(M.RULES) do
        sm:set_property("forbid_" .. rule, "false")
    end
    for _, portal in ipairs(EXITS) do
        sm:map(TOURNAMENT_MAP):portal(portal):script("")
    end
    if champion == 0 then
        notice(sm, "[미니게임최강전] 우승자 없이 끝났습니다.")
    else
        notice(sm, string.format("[미니게임최강전] %s님이 우승했습니다!", name(sm, champion)))
    end
    for place, id in ipairs({ champion, second }) do
        if id ~= 0 then
            local item, count = prize(sm, place)
            on_map("award", id, place, item, count)
        end
    end
    local player = find(sm:map(TOURNAMENT_MAP), champion)
    if player ~= nil then
        player:tournament_round(1)
    end
    show_clock(sm, PRIZE_STAY_MS)
    notice(sm, "나가는 포탈이 열렸습니다. 5분 뒤에는 모두 밖으로 나갑니다.")
    sm:after("winner_stay", PRIZE_STAY_MS, "on_winner_timeout")
end

-- The round is over when every pair has its winner, 0 for a draw. A match may end while other pairs still take their seats.
local function settle(sm)
    if sm:get_property("seating") == "true" then
        return
    end
    for pair = 1, left_players(sm) / 2 do
        if sm:get_property("won:" .. pair) == "" then
            return
        end
    end
    sm:cancel("tournament")
    sm:after("tournament", CLOSING_MS, "on_tournament_advance")
end

M.hooks = {
    on_tournament_round = function(sm)
        local left = left_players(sm)
        local players = players_of(sm, left)
        local seated = 0
        sm:set_property("seating", "true")
        for pair = 1, left / 2 do
            sm:set_property("won:" .. pair, "")
        end
        for pair = 1, left / 2 do
            local first = players[pair * 2 - 1]
            local second = players[pair * 2]
            local result = on_map("seat", first, second, sm:get_property("game"), left, pair) or "0"
            if result == "seated" then
                seated = seated + 1
                notice(sm, string.format("[%s] %s 대 %s", round_name(left), name(sm, first), name(sm, second)))
            else
                sm:set_property("won:" .. pair, result)
                local player = find(sm:map(TOURNAMENT_MAP), tonumber(result))
                if player ~= nil and left > 2 then
                    player:tournament_walkover(left / 2)
                end
            end
        end
        sm:set_property("seating", "false")
        if seated > 0 then
            sm:after("tournament", OPENING_MS, "on_tournament_open")
        end
        settle(sm)
    end,

    on_tournament_open = function(sm)
        on_map("start_matches")
        show_clock(sm, MATCH_MS)
        sm:after("tournament", MATCH_MS, "on_tournament_limit")
    end,

    on_tournament_limit = function(sm)
        notice(sm, "[미니게임최강전] 제한 시간이 지나 끝나지 않은 경기는 무승부가 되었습니다.")
        on_map("draw_matches")
    end,

    on_match_over = function(sm, pair, winner)
        sm:set_property("won:" .. pair, tostring(winner))
        settle(sm)
    end,

    on_tournament_advance = function(sm)
        local left = left_players(sm)
        local before = players_of(sm, left)
        local after = {}
        local remaining = {}
        for pair = 1, left / 2 do
            after[pair] = tonumber(sm:get_property("won:" .. pair))
            if after[pair] ~= 0 then
                remaining[#remaining + 1] = after[pair]
            end
        end
        set_players(sm, left / 2, after)
        if #remaining < 2 then
            local champion = remaining[1] or 0
            local second = 0
            if left == 2 and champion ~= 0 then
                second = before[1] + before[2] - champion
            end
            show_table(sm)
            finish(sm, champion, second)
            return
        end
        for _, id in ipairs(remaining) do
            local player = find(sm:map(TOURNAMENT_MAP), id)
            if player ~= nil then
                player:tournament_round(left / 2)
            end
        end
        rest(sm)
    end,
}

return M
