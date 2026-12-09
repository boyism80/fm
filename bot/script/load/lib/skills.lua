-- The bot's skills by what it does with them: buffs it keeps up and attacks it swings.

local skills = {}

skills.HEAL = 2301002
skills.BERSERK = 1320006

-- Buffs a player keeps up while hunting, by skill id.
skills.BUFFS = {
    [1001003] = true, -- Iron Body
    [1101004] = true, -- Sword Booster (Fighter)
    [1101005] = true, -- Axe Booster
    [1101006] = true, -- Rage
    [1101007] = true, -- Power Guard (Fighter)
    [1111002] = true, -- Combo Attack: Panic and Coma swing only on its orbs
    [1121000] = true, -- Maple Warrior (Hero)
    [1121002] = true, -- Power Stance (Hero)
    [1201004] = true, -- Sword Booster (Page)
    [1201005] = true, -- Blunt Weapon Booster
    [1201007] = true, -- Power Guard (Page)
    [1211003] = true, -- Flame Charge (sword): Charged Blow swings only on a charge
    [1211004] = true, -- Fire Charge (blunt)
    [1211005] = true, -- Blizzard Charge (sword)
    [1211006] = true, -- Ice Charge (blunt)
    [1211007] = true, -- Thunder Charge (sword)
    [1211008] = true, -- Lightning Charge (blunt)
    [1221000] = true, -- Maple Warrior (Paladin)
    [1221002] = true, -- Power Stance (Paladin)
    [1221003] = true, -- Holy Charge (sword)
    [1221004] = true, -- Divine Charge (blunt)
    [1301004] = true, -- Spear Booster
    [1301005] = true, -- Polearm Booster
    [1301006] = true, -- Iron Will
    [1301007] = true, -- Hyper Body
    [1321000] = true, -- Maple Warrior (Dark Knight)
    [1321002] = true, -- Power Stance (Dark Knight)
    [2001002] = true, -- Magic Guard
    [2001003] = true, -- Magic Armor
    [2101001] = true, -- Meditation (F/P)
    [2111005] = true, -- Spell Booster (F/P)
    [2121000] = true, -- Maple Warrior (F/P)
    [2201001] = true, -- Meditation (I/L)
    [2211005] = true, -- Spell Booster (I/L)
    [2221000] = true, -- Maple Warrior (I/L)
    [2301003] = true, -- Invincible
    [2301004] = true, -- Bless
    [2311003] = true, -- Holy Symbol
    [2321000] = true, -- Maple Warrior (Bishop)
    [3001003] = true, -- Focus
    [3101002] = true, -- Bow Booster
    [3101004] = true, -- Soul Arrow (bow)
    [3121000] = true, -- Maple Warrior (Bowmaster)
    [3121002] = true, -- Sharp Eyes (Bowmaster)
    [3201002] = true, -- Crossbow Booster
    [3201004] = true, -- Soul Arrow (crossbow)
    [3221000] = true, -- Maple Warrior (Marksman)
    [3221002] = true, -- Sharp Eyes (Marksman)
    [4101003] = true, -- Claw Booster
    [4101004] = true, -- Haste (claw)
    [4111002] = true, -- Shadow Partner: takes a Summoning Rock each cast
    [4121000] = true, -- Maple Warrior (Night Lord)
    [4201002] = true, -- Dagger Booster
    [4201003] = true, -- Haste (dagger)
    [4221000] = true, -- Maple Warrior (Shadower)
    [5101006] = true, -- Knuckle Booster
    [5111005] = true, -- Transformation: Shockwave swings only in a morph
    [5121000] = true, -- Maple Warrior (Buccaneer)
    [5121003] = true, -- Super Transformation: Demolition and Snatch swing only in it
    [5201003] = true, -- Gun Booster
    [5221000] = true, -- Maple Warrior (Corsair)
    [5221006] = true, -- Battleship: Battleship Cannon and Torpedo fire only from it, and a ride keeps till it breaks
}

-- Summons the bot keeps out on its ground: the bot's client attacks with them on its own (summon.go). A warp leaves a
-- summon behind, so the bot casts none on the way. Gaviota (5211002) is none of them: it ends at its first attack
-- (the game's 5211002.lua on_attack), so its time is not how long it stays out.
skills.SUMMONS = {
    [1321007] = true, -- Beholder
    [2121005] = true, -- Elquines
    [2221005] = true, -- Ifrit
    [2311006] = true, -- Summon Dragon: takes a Summoning Rock each cast
    [2321003] = true, -- Bahamut
    [3111005] = true, -- Silver Hawk: takes a Summoning Rock each cast
    [3121006] = true, -- Phoenix
    [3211005] = true, -- Golden Eagle: takes a Summoning Rock each cast
    [3221005] = true, -- Frostprey
    [5211001] = true, -- Octopus
}

-- Buffs that put out one another: of each list the bot keeps one. One charge sits on the weapon at a time, Super
-- Transformation is the morph Transformation grows into, and a summon of the fourth job replaces the third job's.
skills.ONE_OF = {
    { 1221003, 1221004, 1211005, 1211006, 1211003, 1211004, 1211007, 1211008 },
    { 5121003, 5111005 },
    { 2321003, 2311006 },
    { 3121006, 3111005 },
    { 3221005, 3211005 },
}

-- Whether the bot keeps buff or summon `id` up: a buff it has that lasts longest of its one-of list at the levels the bot has,
-- the earlier on a tie, so a charge it put one point in does not keep it recasting.
function skills.keeps(s, id)
    if not (skills.BUFFS[id] or skills.SUMMONS[id]) or s.skills[id] == nil then
        return false
    end
    for _, list in ipairs(skills.ONE_OF) do
        local best, best_time = nil, -1
        local listed = false
        for _, other in ipairs(list) do
            listed = listed or other == id
            local sk = s.skills[other] ~= nil and skill(other) or nil
            if sk ~= nil and sk.time > best_time then
                best, best_time = other, sk.time
            end
        end
        if listed and best ~= id then
            return false
        end
    end
    return true
end

-- Attack skills the bot has for the given ground, in order of what each is worth on a full crowd: weak elements more,
-- immune ones never, Heal first on an undead ground. The hunt swings the one that does the most damage on the mobs it
-- would reach.
function skills.attacks(s, g)
    local list = {}
    for id in pairs(s.skills) do
        local sk = skill(id)
        if sk ~= nil and sk.attack and id ~= skills.HEAL then
            local power = math.max(sk.damage, sk.mad * 3, 100) * sk.hits
            if g ~= nil and sk.elem ~= "" then
                if (g.immune[sk.elem] or 0) > 0.3 then
                    power = 0
                else
                    power = power * (1 + (g.weak[sk.elem] or 0))
                end
            end
            if power > 0 then
                list[#list + 1] = { id = id, crowd = power * math.max(sk.mob_count, 1) }
            end
        end
    end
    table.sort(list, function(p, q) return p.crowd > q.crowd end)
    if g ~= nil and s.skills[skills.HEAL] ~= nil and g.undead > 0.5 then
        table.insert(list, 1, { id = skills.HEAL })
    end
    list[#list + 1] = { id = 0 }
    return list
end

-- The most MP one of the bot's attacks takes.
function skills.dearest(s)
    local most = 0
    for _, a in ipairs(skills.attacks(s)) do
        if a.id ~= 0 then
            most = math.max(most, skill(a.id).mp)
        end
    end
    return most
end

return skills
