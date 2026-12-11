-- The bot's skills by what it does with them: buffs it keeps up and attacks it swings.

local skills = {}

skills.HEAL = 2301002
skills.BERSERK = 1320006

-- The share of a buff's time that may be left as the bot casts it again. A cast waits for the swing, the flight or the
-- hit under way, for the buffs that end with it, and for a place where no hit throws the bot off its floor, so a bot
-- that waits for the last moment stands without the buff: a mage whose Magic Guard is out dies of one blow.
local RENEW = 0.1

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
    [2121004] = true, -- Infinity (F/P)
    [2201001] = true, -- Meditation (I/L)
    [2211005] = true, -- Spell Booster (I/L)
    [2221000] = true, -- Maple Warrior (I/L)
    [2221004] = true, -- Infinity (I/L)
    [2301003] = true, -- Invincible
    [2301004] = true, -- Bless
    [2311003] = true, -- Holy Symbol
    [2321000] = true, -- Maple Warrior (Bishop)
    [2321004] = true, -- Infinity (Bishop)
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
    [5121009] = true, -- Speed Infusion
    [5201003] = true, -- Gun Booster
    [5221000] = true, -- Maple Warrior (Corsair)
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

-- Whether the bot keeps buff or summon `id` up: a buff it has that is the best of its one-of list at the levels the bot
-- has, the earlier on a tie. A charge is best by what it does to the mobs of the map (charge), so one it put a point in
-- or whose element the mobs resist does not keep it recasting; another buff by how long it lasts.
function skills.keeps(s, id)
    if not (skills.BUFFS[id] or skills.SUMMONS[id]) or s.skills[id] == nil then
        return false
    end
    for _, list in ipairs(skills.ONE_OF) do
        local best, best_score = nil, -1
        local listed = false
        for _, other in ipairs(list) do
            listed = listed or other == id
            local sk = s.skills[other] ~= nil and skill(other) or nil
            local score = sk ~= nil and (sk.charge or sk.time) or nil
            if score ~= nil and score > best_score then
                best, best_score = other, score
            end
        end
        if listed and best ~= id then
            return false
        end
    end
    return true
end

-- How much of buff sk may be left as the bot casts it again. On a rope the cast holds the bot rope_seconds against
-- cast_seconds on a floor, so it is cast early there as long as the time it saves pays for the buff time it throws
-- away: rope_seconds over what the cast then keeps costs no more than cast_seconds over what one on the floor keeps.
local function renew_at(s, sk)
    local late = RENEW * sk.time + sk.seconds
    if not s.on_rope or sk.rope_seconds >= sk.cast_seconds then
        return late
    end
    return math.max(late, sk.time - (sk.time - late) * sk.rope_seconds / sk.cast_seconds)
end

-- The reflex that keeps the skills of a list (BUFFS or SUMMONS) up: it casts one again once no more of its time is
-- left than renew_at allows, the one that ends first before the others.
function skills.keep_up(list, why)
    return function(s)
        local next_id, least = nil, nil
        for id in pairs(s.skills) do
            local sk = list[id] and skills.keeps(s, id) and skill(id) or nil
            local left = s.buffs[id] or 0
            if sk and left <= renew_at(s, sk) and (least == nil or left < least)
                and sk.refusal == "" and not blocked({ kind = "cast", skill = id }) then
                next_id, least = id, left
            end
        end
        if next_id ~= nil then
            return { kind = "cast", skill = next_id }, why
        end
    end
end

return skills
