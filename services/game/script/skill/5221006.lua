-- Skill name (String.wz/Skill.img.xml): 배틀쉽

local VEHICLE = 1932000
local GAUGE = 5221999
-- The client's gauge counts the battleship's HP in tens, 200 * (level + 2 * skill level - 120) of them when whole.
local GAUGE_UNIT = 10

local function show_gauge(me, hp)
    me:show_skill_cooldown(GAUGE, math.ceil(hp / GAUGE_UNIT))
end

return {
    manual_cooldown = true,

    on_activated = function(me, skill, params)
        return me:ride(skill, VEHICLE)
    end,

    on_ride = function(me, skill)
        local max_hp = GAUGE_UNIT * math.max(200 * (me:level() + 2 * skill:level() - 120), 1)
        local _, _, _, hp = me:mount()
        if hp == 0 or hp > max_hp then
            hp = max_hp
            me:set_mount_hp(hp)
        end
        if hp < max_hp then
            show_gauge(me, hp)
        end
    end,

    on_rider_damaged = function(me, skill, damage)
        local _, _, _, hp = me:mount()
        hp = math.max(hp - damage, 0)
        me:set_mount_hp(hp)
        show_gauge(me, hp)
        if hp > 0 then
            return
        end
        me:dismount()
        skill:cooldown(skill:effect().cooldown)
    end
}
