-- Skill name (String.wz/Skill.img.xml): 스피릿 자벨린

local SPIRIT_CLAW_CONSUME_COUNT = 200

-- The client picks the stars and names them.
local function has_stars(me, star)
    local count = 0
    for _, item in pairs(me:item(star)) do
        if item:wz():consume_type() ~= ConsumeType.Shuriken then
            return false
        end
        count = count + item:count()
    end
    return count >= SPIRIT_CLAW_CONSUME_COUNT
end

return {
    on_activating = function(me, skill, params)
        return params.star ~= nil and has_stars(me, params.star)
    end,

    on_activated = function(me, skill, params)
        me:rmitem(params.star, SPIRIT_CLAW_CONSUME_COUNT)
        local effect = skill:effect()
        local value = 1
        if effect ~= nil then
            value = effect.x
        end
        me:buff(skill, BuffFlag.SpiritClaw, value)
    end
}
