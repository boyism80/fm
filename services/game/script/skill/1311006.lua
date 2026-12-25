-- Skill name (String.wz/Skill.img.xml): 드래곤 로어

return {
    on_activating = function(me, skill, params)
        return me:hp() * 100 >= me:max_hp() * 50
    end,

    on_activated = function(me, skill, params)
        local effect = skill:effect()
        if effect == nil then
            return
        end
        local max_hp = me:max_hp()
        if effect.x > 0 then
            local hp_loss = math.floor(max_hp * effect.x / 100)
            if hp_loss > 0 then
                me:hp(math.max(me:hp() - hp_loss, 1), true)
            end
        end
        if effect.y > 0 then
            me:debuff(DebuffFlag.Stun, effect.y * 1000)
        end
    end
}
