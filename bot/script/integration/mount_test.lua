local pq = require("script/integration/lib/party_quest")
local route = require("script/integration/lib/route")

local HENESYS_PARK = 100000200
local NO_MOUNT_MAP = 101000100
local TAMING_MOB = 1902000
local SADDLE = 1912000
local FOOD = 2260000
local MONSTER_RIDER = 1004
local BATTLESHIP = 5221006
local BATTLESHIP_VEHICLE = 1932000
local BATTLESHIP_GAUGE = 5221999
local EQUIP = 1
local TAMING_MOB_SLOT = -18
local SADDLE_SLOT = -19
local HIT_ENV = -3
local RIDER_QUEST = 6002
local RIDER_QUEST_NPC = 2060005
local RIDER_QUEST_ITEMS = "4031507:5,4031508:5"
local QUEST_START = 1
local QUEST_COMPLETE = 2
local SHANE_QUEST = 2050

local function check(ctx, ok, message)
    if ok == false then
        return ctx:fail(message)
    end
    return true
end

local function setup(ctx, bot, level, class, items)
    if pq.command(bot, "/봇초기화 " .. level .. " " .. class .. " 0 " .. items, "봇초기화 완료") == false then
        return ctx:fail(bot:name() .. " 봇 초기화 실패")
    end
    if bot:instance_move(HENESYS_PARK) == false then
        return ctx:fail(bot:name() .. " 맵 이동 실패")
    end
    return true
end

local function mount(ctx, bot)
    local p = pq.command(bot, "/탈것정보", "탈것 레벨")
    if p == false then
        ctx:fail(bot:name() .. " 탈것 정보 없음")
        return nil
    end
    local level, exp, fatigue, hp, vehicle = p.message:match("탈것 레벨 (%d+) 경험치 (%d+) 피로도 (%d+) HP (%d+) 탑승 (%d+)")
    return {
        level = tonumber(level),
        exp = tonumber(exp),
        fatigue = tonumber(fatigue),
        hp = tonumber(hp),
        vehicle = tonumber(vehicle),
    }
end

local function riding(ctx, bot, vehicle, what)
    local m = mount(ctx, bot)
    if m == nil then
        return false
    end
    return check(ctx, m.vehicle == vehicle, bot:name() .. " " .. what .. ": 탑승 " .. tostring(m.vehicle))
end

local function unlocked(ctx, bot, pkt, what)
    local p = bot:request(resp.update_stats, pkt, function(p)
        return p.unlock_action
    end, 3000)
    if p == false then
        return ctx:fail(bot:name() .. " 잠금이 풀리지 않음: " .. what)
    end
    return true
end

local function learn(ctx, bot, skill_id)
    if pq.command(bot, "/스킬레벨 " .. skill_id .. " 1", "스킬레벨 설정") == false then
        return ctx:fail(bot:name() .. " 스킬 배우기 실패: " .. skill_id)
    end
    return true
end

local function ride(ctx, bot, skill_id)
    return unlocked(ctx, bot, req.active_skill { skill_id = skill_id, skill_level = 1 }, "탑승 " .. skill_id)
end

local function wear(ctx, bot, item_id, slot)
    if bot:request(resp.inventory_operation, req.move_item { inventory_type = EQUIP, source = bot:slot(item_id) or 0, dest = slot, count = 1 }, nil, 3000) == false then
        return ctx:fail(bot:name() .. " 장착 실패: " .. item_id)
    end
    return true
end

local function rider(ctx, bot, quests)
    if setup(ctx, bot, 70, 0, TAMING_MOB .. ":1," .. SADDLE .. ":1," .. FOOD .. ":5 " .. (quests or "-")) == false then
        return false
    end
    if learn(ctx, bot, MONSTER_RIDER) == false then
        return false
    end
    if wear(ctx, bot, TAMING_MOB, TAMING_MOB_SLOT) == false then
        return false
    end
    return wear(ctx, bot, SADDLE, SADDLE_SLOT)
end

local function ride_without_equipment(ctx)
    local bot = ctx:bot(0)
    if setup(ctx, bot, 70, 0, TAMING_MOB .. ":1") == false then
        return false
    end
    if learn(ctx, bot, MONSTER_RIDER) == false then
        return false
    end
    if ride(ctx, bot, MONSTER_RIDER) == false then
        return false
    end
    if riding(ctx, bot, 0, "장비 없이 탑승") == false then
        return false
    end

    if wear(ctx, bot, TAMING_MOB, TAMING_MOB_SLOT) == false then
        return false
    end
    if ride(ctx, bot, MONSTER_RIDER) == false then
        return false
    end
    return riding(ctx, bot, 0, "안장 없이 탑승")
end

local function ride_and_dismount(ctx)
    local bot = ctx:bot(1)
    local watcher = ctx:bot(2)
    if setup(ctx, watcher, 30, 0, "-") == false then
        return false
    end
    if rider(ctx, bot) == false then
        return false
    end

    local p = bot:request_on(watcher, resp.update_ridding, req.active_skill { skill_id = MONSTER_RIDER, skill_level = 1 },
        function(p)
            return p.character_id == bot:id()
        end, 3000)
    if p == false then
        return ctx:fail("주변 유저가 탑승을 보지 못함")
    end
    if check(ctx, p.mount_id == TAMING_MOB and p.skill_id == MONSTER_RIDER, "주변 탑승 패킷 값이 다름: " .. p.mount_id .. " " .. p.skill_id) == false then
        return false
    end
    if riding(ctx, bot, TAMING_MOB, "탑승") == false then
        return false
    end

    bot:send(req.cancel_buff { source_id = MONSTER_RIDER })
    if riding(ctx, bot, 0, "버프 취소 후") == false then
        return false
    end

    if ride(ctx, bot, MONSTER_RIDER) == false then
        return false
    end
    if riding(ctx, bot, TAMING_MOB, "다시 탑승") == false then
        return false
    end
    if bot:request(resp.inventory_operation, req.move_item { inventory_type = EQUIP, source = TAMING_MOB_SLOT, dest = 1, count = 1 }, nil, 3000) == false then
        return ctx:fail("길들인 몬스터 해제 실패")
    end
    return riding(ctx, bot, 0, "길들인 몬스터 해제 후")
end

local function feed(ctx)
    local bot = ctx:bot(3)
    if rider(ctx, bot) == false then
        return false
    end

    local p = bot:request(resp.update_mount, req.use_mount_food { slot = bot:slot(FOOD) or 0, item_id = FOOD }, nil, 3000)
    if p == false then
        return ctx:fail("탑승 전 먹이 후 탈것 정보 없음")
    end
    if check(ctx, p.fatigue == 0 and p.level_up == false, "피로도 0에서 탑승 전 먹이가 탈것을 바꿈") == false then
        return false
    end

    if ride(ctx, bot, MONSTER_RIDER) == false then
        return false
    end
    p = bot:request(resp.update_mount, req.normal_chat { message = "/탈것피로도 50" }, nil, 3000)
    if p == false then
        return ctx:fail("피로도 설정 후 탈것 정보 없음")
    end
    if check(ctx, p.fatigue == 50, "피로도 설정이 다름: " .. p.fatigue) == false then
        return false
    end

    p = bot:request(resp.update_mount, req.use_mount_food { slot = bot:slot(FOOD) or 0, item_id = FOOD }, nil, 3000)
    if p == false then
        return ctx:fail("먹이 후 탈것 정보 없음")
    end
    if check(ctx, p.fatigue == 20, "먹이 후 피로도가 다름: " .. p.fatigue) == false then
        return false
    end
    if check(ctx, p.level == 2 and p.level_up and p.exp >= 15 and p.exp <= 24, string.format("먹이 경험치/레벨업이 다름: 레벨 %d 경험치 %d", p.level, p.exp)) == false then
        return false
    end

    p = bot:request(resp.update_mount, req.use_mount_food { slot = bot:slot(FOOD) or 0, item_id = FOOD }, nil, 3000)
    if p == false then
        return ctx:fail("두 번째 먹이 후 탈것 정보 없음")
    end
    if check(ctx, p.fatigue == 0, "피로도가 0 아래로 내려감: " .. p.fatigue) == false then
        return false
    end
    local exp = p.exp

    p = bot:request(resp.update_mount, req.use_mount_food { slot = bot:slot(FOOD) or 0, item_id = FOOD }, nil, 3000)
    if p == false then
        return ctx:fail("피로도 0 먹이 후 탈것 정보 없음")
    end
    if check(ctx, p.exp == exp and p.level_up == false, "피로도 0에서 경험치를 얻음") == false then
        return false
    end
    ctx:sleep(300)
    return check(ctx, (bot:items()[FOOD] or 0) == 1, "먹이 개수가 다름: " .. tostring(bot:items()[FOOD]))
end

local function tired(ctx)
    local bot = ctx:bot(4)
    if rider(ctx, bot) == false then
        return false
    end
    if ride(ctx, bot, MONSTER_RIDER) == false then
        return false
    end
    if pq.command(bot, "/탈것피로도 99", "탈것 피로도 99") == false then
        return ctx:fail("피로도 설정 실패")
    end
    if pq.command(bot, "/탈것피로", "탈것 피로도 100") == false then
        return ctx:fail("피로도가 한계에 이르지 않음")
    end
    if riding(ctx, bot, 0, "피로도 한계") == false then
        return false
    end

    if ride(ctx, bot, MONSTER_RIDER) == false then
        return false
    end
    if riding(ctx, bot, 0, "피로도 100에서 탑승") == false then
        return false
    end

    local p = bot:request(resp.update_mount, req.use_mount_food { slot = bot:slot(FOOD) or 0, item_id = FOOD }, nil, 3000)
    if p == false then
        return ctx:fail("피로도 100 먹이 후 탈것 정보 없음")
    end
    if check(ctx, p.fatigue == 70, "피로도 100 먹이 후 피로도가 다름: " .. p.fatigue) == false then
        return false
    end
    if ride(ctx, bot, MONSTER_RIDER) == false then
        return false
    end
    return riding(ctx, bot, TAMING_MOB, "먹이 후 다시 탑승")
end

local function persistence(ctx)
    local bot = ctx:bot(5)
    if setup(ctx, bot, 30, 0, "-") == false then
        return false
    end
    if pq.command(bot, "/탈것레벨 5", "탈것 레벨 5 경험치 105") == false then
        return ctx:fail("탈것 레벨 설정 실패")
    end
    if pq.command(bot, "/탈것피로도 30", "탈것 피로도 30") == false then
        return ctx:fail("탈것 피로도 설정 실패")
    end
    if bot:transfer(1) == false then
        return ctx:fail("채널 이동 실패")
    end
    local m = mount(ctx, bot)
    if m == nil then
        return false
    end
    return check(ctx, m.level == 5 and m.exp == 105 and m.fatigue == 30,
        string.format("채널 이동 후 탈것 상태가 다름: %d %d %d", m.level, m.exp, m.fatigue))
end

local function no_mount_map(ctx)
    local bot = ctx:bot(6)
    if rider(ctx, bot, SHANE_QUEST .. ":" .. QUEST_COMPLETE) == false then
        return false
    end
    if ride(ctx, bot, MONSTER_RIDER) == false then
        return false
    end
    if riding(ctx, bot, TAMING_MOB, "탑승") == false then
        return false
    end
    if route.travel_instance(ctx, bot, NO_MOUNT_MAP) == false then
        return ctx:fail("탈것 금지 맵 이동 실패")
    end
    return riding(ctx, bot, 0, "탈것 금지 맵 진입")
end

local function quest_reward(ctx)
    local bot = ctx:bot(8)
    if setup(ctx, bot, 70, 111, RIDER_QUEST_ITEMS) == false then
        return false
    end
    local p, name = bot:request({ resp.warp, resp.notice }, req.normal_chat { message = "/퀘스트시작준비 " .. RIDER_QUEST },
        function(p, name)
            return name == resp.warp or p.message:find("NPC", 1, true) ~= nil
        end, 5000)
    if p == false then
        return ctx:fail("퀘스트 시작 준비 실패")
    end
    p = bot:request(resp.update_quest,
        req.quest_action { mode = QUEST_START, quest_id = RIDER_QUEST, npcid = RIDER_QUEST_NPC }, function(p)
            return p.quest_status.quest_id == RIDER_QUEST and p.quest_status.status == 1
        end, 5000)
    if p == false then
        return ctx:fail("몬스터 라이딩 퀘스트 시작 실패")
    end

    p = bot:request(resp.update_skills,
        req.quest_action { mode = QUEST_COMPLETE, quest_id = RIDER_QUEST, npcid = RIDER_QUEST_NPC }, function(p)
            return p.skill_id == MONSTER_RIDER
        end, 5000)
    if p == false then
        return ctx:fail("3차 직업이 퀘스트 보상으로 몬스터 라이딩을 받지 못함")
    end
    return check(ctx, p.level == 1, "몬스터 라이딩 레벨이 다름: " .. p.level)
end

local function battleship(ctx)
    local bot = ctx:bot(7)
    if setup(ctx, bot, 130, 522, "-") == false then
        return false
    end
    if learn(ctx, bot, BATTLESHIP) == false then
        return false
    end
    if pq.command(bot, "/체력바꾸기 30000", "체력 설정") == false then
        return ctx:fail("체력 설정 실패")
    end
    if pq.command(bot, "/마력바꾸기 30000", "마력 설정") == false then
        return ctx:fail("마력 설정 실패")
    end

    if ride(ctx, bot, BATTLESHIP) == false then
        return false
    end
    local m = mount(ctx, bot)
    if m == nil then
        return false
    end
    if check(ctx, m.vehicle == BATTLESHIP_VEHICLE and m.hp == 24000, string.format("배틀쉽 탑승 상태가 다름: 탑승 %d HP %d", m.vehicle, m.hp)) == false then
        return false
    end

    bot:send(req.cancel_buff { source_id = BATTLESHIP })
    if riding(ctx, bot, 0, "배틀쉽 버프 취소 후") == false then
        return false
    end
    if ride(ctx, bot, BATTLESHIP) == false then
        return false
    end
    if riding(ctx, bot, BATTLESHIP_VEHICLE, "배틀쉽 다시 탑승") == false then
        return false
    end

    local p = bot:request(resp.skill_cooldown, req.damaged { type = HIT_ENV, damage = 100 }, function(p)
        return p.skill_id == BATTLESHIP_GAUGE
    end, 3000)
    if p == false then
        return ctx:fail("배틀쉽 게이지 갱신 없음")
    end
    if check(ctx, p.remaining_sec == 2390, "배틀쉽 HP가 다름: " .. p.remaining_sec) == false then
        return false
    end

    -- A channel change keeps the damaged battleship's HP, shown again when it rides into the new channel.
    for _, channel in ipairs({ 1, 0 }) do
        local gauge = nil
        ctx:hook("battleship_transfer", function(_, b, p, name)
            if b:id() == bot:id() and name == resp.skill_cooldown and p.skill_id == BATTLESHIP_GAUGE then
                gauge = p.remaining_sec
            end
        end)
        if bot:transfer(channel) == false then
            return ctx:fail("채널 " .. channel .. " 이동 실패")
        end
        ctx:sleep(1000)
        if check(ctx, gauge == 2390, "채널 이동 뒤 배틀쉽 HP가 다름: " .. tostring(gauge)) == false then
            return false
        end
    end

    p = bot:request(resp.skill_cooldown, req.damaged { type = HIT_ENV, damage = 24000 }, function(p)
        return p.skill_id == BATTLESHIP
    end, 3000)
    if p == false then
        return ctx:fail("배틀쉽 파괴 후 쿨다운 없음")
    end
    if check(ctx, p.remaining_sec == 90, "배틀쉽 쿨다운이 다름: " .. p.remaining_sec) == false then
        return false
    end
    if riding(ctx, bot, 0, "배틀쉽 파괴") == false then
        return false
    end

    if ride(ctx, bot, BATTLESHIP) == false then
        return false
    end
    return riding(ctx, bot, 0, "쿨다운 중 배틀쉽 탑승")
end

test_suite {
    name = "Mount: 탑승·하차·피로도·먹이·배틀쉽",
    bot_count = 9,

    scenarios = {
        ride_without_equipment,
        ride_and_dismount,
        feed,
        tired,
        persistence,
        no_mount_map,
        battleship,
        quest_reward,
    },
}
