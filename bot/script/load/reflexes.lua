-- Reflexes cut into whatever the living bot is doing and leave it to go on afterwards: potions, a mate's call to
-- gather, and buffs.

local bag = require("lib.bag")
local skills = require("lib.skills")

-- How a party buff gathers the party, by the variant under trial (docs/bot-history.ko.md 2026-12-03):
-- gather waits up to 10 s for mates within 120, wide waits up to 5 s for mates within 250, none casts at once.
-- none earned the most exp in the 5-minute comparison and is the default.
local RALLIES = {
    gather = { reach = 120, wait = 10 },
    wide = { reach = 250, wait = 5 },
    none = { reach = 0, wait = 0 },
}
local RALLY = RALLIES[VARIANT] or RALLIES.none

local function survive_hp(s)
    local band = bag.band(s, "hp")
    if s.hp < s.max_hp * band.low then
        local id = bag.pick_potion(s, "hp", s.max_hp * band.high - s.hp)
        if id ~= nil then
            return { kind = "use", item = id }, "survive.hp"
        end
    end
end

local function survive_mp(s)
    if s.mp < s.max_mp * bag.band(s, "mp").low then
        local id = bag.pick_potion(s, "mp", s.max_mp - s.mp)
        if id ~= nil then
            return { kind = "use", item = id }, "survive.mp"
        end
    end
end

local function near(s, x, y)
    return math.abs(s.x - x) <= RALLY.reach and math.abs(s.y - y) <= 60
end

-- Answer a mate's call to gather.
local function answer_rally(s)
    local rally = s.party ~= nil and s.party.rally or nil
    if rally ~= nil and not rally.mine and rally.map == s.map then
        if not near(s, rally.x, rally.y) then
            return { kind = "move", x = rally.x, y = rally.y }, "rally.go"
        end
        return { kind = "hold" }, "rally.hold"
    end
end

-- Mates of a joined party standing in my map.
local function mates_here(s)
    local list = {}
    if s.party == nil or not s.party.joined then
        return list
    end
    for _, m in ipairs(s.party.mates) do
        if m.joined and m.map == s.map then
            list[#list + 1] = m
        end
    end
    return list
end

-- A party buff waits until the mates in the map stand near; the call ends on its own after a while.
local function cast_party_buff(s, id)
    local here = mates_here(s)
    if #here == 0 or RALLY.wait == 0 then
        return { kind = "cast", skill = id }, "buff"
    end
    call_rally()
    local rally = s.party.rally
    for _, m in ipairs(here) do
        if not near(s, m.x, m.y) and (rally == nil or rally.age < RALLY.wait) then
            return { kind = "hold" }, "rally.wait"
        end
    end
    return { kind = "cast", skill = id }, "rally.cast"
end

-- Keep buffs up; a party buff gathers the party first.
local function keep_buffs(s)
    local calling = false
    for id in pairs(s.skills) do
        local left = s.buffs[id] or 0
        local sk = skill(id)
        local cast = { kind = "cast", skill = id }
        local keeps = skills.keeps(s, id) and not skills.SUMMONS[id] and sk ~= nil
        if keeps and left < 5 and sk.refusal == "" and s.mp > sk.mp + 10 and not blocked(cast) then
            if sk.party then
                return cast_party_buff(s, id)
            end
            return cast, "buff"
        end
        if keeps and sk.party and left < 5 then
            calling = true
        end
    end
    local rally = s.party ~= nil and s.party.rally or nil
    if rally ~= nil and rally.mine and not calling then
        end_rally()
    end
end

return { survive_hp, survive_mp, answer_rally, keep_buffs }
