-- Skill name (String.wz/Skill.img.xml): 서포트 옥토퍼스

return {
    on_activated = function(me, skill, params)
        local effect = skill:effect()
        if effect == nil then
            return
        end
        if effect.time <= 0 then
            return
        end
        me:buff(skill, BuffFlag.Summon, 1)
        me:create_summon(skill:wz():id(), skill:level(), effect.time, SummonMovementType.Stationary, SummonType.Normal,
            params.spot)
    end,

    on_unbuff = function(me, skill)
        local wz = skill:wz()
        me:remove_summon(wz:id())
    end
}
