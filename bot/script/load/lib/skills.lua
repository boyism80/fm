-- The bot's skills by what it does with them: buffs it keeps up and attacks it swings.

local skills = {}

skills.HEAL = 2301002

-- Buffs a player keeps up while hunting, by skill id.
skills.BUFFS = {
    [1001003] = true, -- Iron Body
    [1101006] = true, -- Rage
    [1111002] = true, -- Combo Attack
    [1301006] = true, -- Iron Will
    [1301007] = true, -- Hyper Body
    [2001002] = true, -- Magic Guard
    [2001003] = true, -- Magic Armor
    [2101001] = true, -- Meditation (F/P)
    [2201001] = true, -- Meditation (I/L)
    [2301003] = true, -- Invincible
    [2301004] = true, -- Bless
    [3001003] = true, -- Focus
    [3101004] = true, -- Soul Arrow (bow)
    [3201004] = true, -- Soul Arrow (crossbow)
    [4101004] = true, -- Haste (claw)
    [4201003] = true, -- Haste (dagger)
}

-- Attack skills the bot has for the given ground, each with what one hit of it on one mob is worth (`power`): weak
-- elements more, immune ones never, Heal above all on an undead ground. The hunt swings the one worth most on the
-- mobs it would reach, so the list is in order of what each is worth on a full crowd.
function skills.attacks(s, g)
    local list = {}
    for id in pairs(s.skills) do
        local sk = skill(id)
        if sk ~= nil and sk.attack and id ~= skills.HEAL then
            local power = math.max(sk.damage, sk.mad * 3, 100) * math.max(sk.attack_count, 1)
            if g ~= nil and sk.elem ~= "" then
                if (g.immune[sk.elem] or 0) > 0.3 then
                    power = 0
                else
                    power = power * (1 + (g.weak[sk.elem] or 0))
                end
            end
            if power > 0 then
                list[#list + 1] = { id = id, power = power, crowd = power * math.max(sk.mob_count, 1) }
            end
        end
    end
    table.sort(list, function(p, q) return p.crowd > q.crowd end)
    if g ~= nil and s.skills[skills.HEAL] ~= nil and g.undead > 0.5 then
        table.insert(list, 1, { id = skills.HEAL, power = math.huge })
    end
    list[#list + 1] = { id = 0, power = 100 }
    return list
end

return skills
