local pq = require("script/integration/lib/party_quest")

local HUNTING_GROUND = 104040000
local SNAIL = 100100
local SNAIL_SHELL = 4000019
local TIMED_MOB = 9300117
local TIMED_MOB_SECONDS = 10
local PART_HP = 700
local SWORD = 1302000
local WEAPON_SLOT = -11
local LEGACY_DROP_MOB = 8200000
local LEGACY_DROP_ITEM = 4000443
local LEGACY_MESO_MIN = 295
local LEGACY_MESO_MAX = 394
local LEGACY_DROP_KILLS = 40

local function command(bot, name, text)
    return bot:request(name, req.normal_chat { message = text })
end

local function spawn(bot, mob_id)
    return bot:request(resp.spawn_mob, req.normal_chat { message = "/몬스터생성 " .. mob_id }, function(p)
        return p.mob.mob_id == mob_id
    end)
end

test_suite {
    name = "Combat Smoke (몹 처치, 드롭, 줍기, 공격자 없는 처치)",
    bot_count = 1,

    on_finished = function(ctx)
        pq.command(ctx:bot(0), "/즉사 on", "즉사 상태: enabled")
    end,

    scenarios = {
        function(ctx)
            local bot = ctx:bot(0)
            if bot:instance_move(HUNTING_GROUND) == false then
                return ctx:fail("사냥터 이동 실패")
            end

            local before = {}
            for _, mob in ipairs(bot:mobs(SNAIL)) do
                before[mob.oid] = true
            end
            if spawn(bot, SNAIL) == false then
                return ctx:fail("달팽이 생성 응답 없음")
            end
            local oid = nil
            for _, mob in ipairs(bot:mobs(SNAIL)) do
                if before[mob.oid] == nil then
                    oid = mob.oid
                end
            end
            if oid == nil then
                return ctx:fail("생성한 달팽이를 찾지 못함")
            end
            if bot:kill(oid) == false then
                return ctx:fail("달팽이 처치 실패")
            end
            for _, mob in ipairs(bot:mobs(SNAIL)) do
                if mob.oid == oid then
                    return ctx:fail("처치한 달팽이가 남아 있음")
                end
            end
            return true
        end,
        function(ctx)
            local bot = ctx:bot(0)
            if command(bot, resp.inventory_operation, "/아이템생성 " .. SNAIL_SHELL .. " 5") == false then
                return ctx:fail("아이템 생성 응답 없음")
            end
            local count = bot:items()[SNAIL_SHELL] or 0
            if count < 5 then
                return ctx:fail("아이템 생성 후 개수: " .. count)
            end

            local oid = bot:drop(SNAIL_SHELL, 2)
            if oid == nil then
                return ctx:fail("아이템 드롭 실패")
            end
            if (bot:items()[SNAIL_SHELL] or 0) ~= count - 2 then
                return ctx:fail("드롭 후 개수: " .. (bot:items()[SNAIL_SHELL] or 0))
            end

            if bot:loot(oid) == false then
                return ctx:fail("아이템 줍기 실패")
            end
            for _, drop in ipairs(bot:drops(SNAIL_SHELL)) do
                if drop.oid == oid then
                    return ctx:fail("주운 아이템이 맵에 남아 있음")
                end
            end
            if (bot:items()[SNAIL_SHELL] or 0) ~= count then
                return ctx:fail("줍기 후 개수: " .. (bot:items()[SNAIL_SHELL] or 0))
            end
            return true
        end,
        -- A mob only the original drop table covers drops that table's item, and meso within its range.
        function(ctx)
            local bot = ctx:bot(0)
            -- A beginner who levels up here is offered a class quest, whose dialog blocks the next scenario.
            if pq.command(bot, "/봇초기화 62 110 0 -", "봇초기화 완료") == false then
                return ctx:fail("봇 초기화 실패")
            end
            local known = {}
            for _, drop in ipairs(bot:drops()) do
                known[drop.oid] = true
            end
            local item, meso = false, nil
            for _ = 1, LEGACY_DROP_KILLS do
                local spawned = spawn(bot, LEGACY_DROP_MOB)
                if spawned == false then
                    return ctx:fail("몬스터 생성 응답 없음")
                end
                if bot:kill(spawned.mob.oid) == false then
                    return ctx:fail("몬스터 처치 실패")
                end
                ctx:sleep(300)
                for _, drop in ipairs(bot:drops()) do
                    if known[drop.oid] == nil then
                        if drop.item == LEGACY_DROP_ITEM then
                            item = true
                        elseif drop.meso > 0 then
                            meso = drop.meso
                        end
                    end
                end
                if item and meso ~= nil then
                    break
                end
            end
            if item == false then
                return ctx:fail("레거시 드롭 표의 아이템이 떨어지지 않음")
            end
            if meso == nil or meso < LEGACY_MESO_MIN or meso > LEGACY_MESO_MAX then
                return ctx:fail(string.format("메소가 레거시 범위 %d~%d 밖: %s", LEGACY_MESO_MIN, LEGACY_MESO_MAX, tostring(meso)))
            end
            return true
        end,
        function(ctx)
            local bot = ctx:bot(0)
            if pq.command(bot, "/봇초기화 62 110 0 " .. SWORD .. ":1 -", "봇초기화 완료") == false then
                return ctx:fail("봇 초기화 실패")
            end
            if bot:request(resp.inventory_operation, req.move_item { inventory_type = 1, source = bot:slot(SWORD) or 0, dest = WEAPON_SLOT, count = 1 }, nil, 3000) == false then
                return ctx:fail("검 착용 실패")
            end
            if pq.command(bot, "/전능 999", "전능 설정") == false then
                return ctx:fail("스탯 설정 실패")
            end
            if pq.command(bot, "/즉사 off", "즉사 상태: disabled") == false then
                return ctx:fail("즉사 끄기 실패")
            end
            if bot:instance_move(HUNTING_GROUND) == false then
                return ctx:fail("사냥터 이동 실패")
            end
            local before = {}
            for _, mob in ipairs(bot:mobs(TIMED_MOB)) do
                before[mob.oid] = true
            end
            if spawn(bot, TIMED_MOB) == false then
                return ctx:fail("몬스터 생성 응답 없음")
            end
            local oid = nil
            for _, mob in ipairs(bot:mobs(TIMED_MOB)) do
                if before[mob.oid] == nil then
                    oid = mob.oid
                end
            end
            if oid == nil then
                return ctx:fail("생성한 몬스터를 찾지 못함")
            end
            bot:attack(oid, PART_HP, 1)
            ctx:sleep(500)
            local alive = false
            for _, mob in ipairs(bot:mobs(TIMED_MOB)) do
                if mob.oid == oid then
                    alive = true
                end
            end
            if not alive then
                return ctx:fail("일부 피해로 몬스터가 죽음")
            end

            local exp = bot:exp()
            local drops = #bot:drops()
            if bot:request(resp.die_mob, nil, function(p)
                    return p.oid == oid
                end, (TIMED_MOB_SECONDS + 5) * 1000) == false then
                return ctx:fail("시간이 지나도 몬스터가 사라지지 않음")
            end
            ctx:sleep(1000)
            if bot:exp() ~= exp then
                return ctx:fail("시간이 지나 사라진 몬스터가 경험치를 줌: " .. (bot:exp() - exp))
            end
            if #bot:drops() ~= drops then
                return ctx:fail("시간이 지나 사라진 몬스터가 드롭함")
            end
            return true
        end,
    },
}
