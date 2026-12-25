local pq = require("script/integration/lib/party_quest")

local HENESYS = 100000000
local FAR_PORTAL = "east00"
local FAR_PORTAL_TARGET = 100010000
local LEAFRE = 240000000
local LIMITED_PORTAL = "east00"
local LIMITED_MAP = 240011000
local LIMITED_LEVEL = 15

-- The command toggles, so it runs again when the bot was already in player mode.
local function player_mode(bot)
    local p = pq.command(bot, "/플레이어모드", "플레이어 모드: ")
    if p == false then
        return false
    end
    if p.message:find("disabled", 1, true) ~= nil then
        return pq.command(bot, "/플레이어모드", "플레이어 모드: enabled") ~= false
    end
    return true
end

test_suite {
    name = "Portal: 먼 포탈·레벨 제한 거절",
    bot_count = 1,

    scenarios = {
        -- A portal is taken only within 200 pixels of it, so one named from across the map is refused.
        function(ctx)
            local bot = ctx:bot(0)
            if bot:instance_move(HENESYS) == false then
                return ctx:fail("헤네시스 이동 실패")
            end
            if player_mode(bot) == false then
                return ctx:fail("플레이어 모드 설정 실패")
            end
            if bot:request(resp.warp, req.direct_warp { portal_name = FAR_PORTAL }, nil, 1500) ~= false then
                return ctx:fail("맵 반대편의 포탈로 이동함")
            end
            local warp = bot:warp(FAR_PORTAL)
            if warp == false or warp.character.map ~= FAR_PORTAL_TARGET then
                return ctx:fail("포탈 앞에서 탄 포탈로 이동하지 않음")
            end
            return true
        end,

        -- A portal into a map with a WZ lvLimit is refused below that level.
        function(ctx)
            local bot = ctx:bot(0)
            if pq.command(bot, "/레벨바꾸기 " .. (LIMITED_LEVEL - 1), "레벨 설정") == false then
                return ctx:fail("레벨 설정 실패")
            end
            if bot:force_instance_move(LEAFRE, "레벨 제한 맵으로 가는 일반 포탈이 있는 마을") == false then
                return ctx:fail("리프레 이동 실패")
            end
            if player_mode(bot) == false then
                return ctx:fail("플레이어 모드 설정 실패")
            end
            if bot:request(resp.warp, req.warp { target = 0xFFFFFFFF, portal_name = LIMITED_PORTAL }, nil, 1500) ~= false then
                return ctx:fail("레벨 제한보다 낮은데 포탈로 이동함")
            end
            if pq.command(bot, "/레벨바꾸기 " .. LIMITED_LEVEL, "레벨 설정") == false then
                return ctx:fail("레벨 설정 실패")
            end
            local warp = bot:warp(LIMITED_PORTAL)
            if warp == false or warp.character.map ~= LIMITED_MAP then
                return ctx:fail("레벨 제한을 넘었는데 포탈로 이동하지 않음")
            end
            return true
        end,
    },
}
