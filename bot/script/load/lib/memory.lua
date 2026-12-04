-- What the bot remembers across its activities: the maps that showed it too hard, how much it carries out, and what
-- its trips out earn.

local bag = require("lib.bag")

local SHORT_TRIP = 300 -- seconds; potions that run out sooner than this mean the ground burns them too fast

local memory = {
    deaths = {},                                      -- map -> deaths there that showed it too hard, when solo
    supply = { hp = 40, mp = 40, projectiles = 800 }, -- how much it carries out, raised when it dies short of potions
    out_since = nil,                                  -- when the bot last started hunting on what it bought in town
    out_worth = nil,                                  -- what its meso and loot were worth then
    earned = { worth = 0, seconds = 0 },              -- the meso and loot it gained hunting and the seconds it hunted
    carries = {},                                     -- stat -> the potion it last carried for it
}

-- A trip out starts when the bot first hunts on what it bought in town.
function memory.start_trip(s)
    if memory.out_since == nil then
        memory.out_since, memory.out_worth = os.time(), s.meso + s.loot
    end
end

-- A trip out ends, by coming back to town or by dying: the meso it picked up and what its loot sells for count
-- toward what it earns.
function memory.end_trip(s)
    if memory.out_since ~= nil then
        memory.earned.worth = memory.earned.worth + s.meso + s.loot - memory.out_worth
        memory.earned.seconds = memory.earned.seconds + os.time() - memory.out_since
    end
    memory.out_since, memory.out_worth = nil, nil
end

-- How many deaths showed a map too hard: the bot's own when solo, every member's in a party.
function memory.hardness(s, map)
    if s.party ~= nil then
        return s.party.hard[map] or 0
    end
    return memory.deaths[map] or 0
end

-- A death means the map was too hard or the bot went out short; remember which. Dying with potions left, or after
-- the potions bought in town ran out within SHORT_TRIP, marks the map where it died too hard (a ground that burns
-- potions that fast is not worth the supply). Running out after a long trip means carrying more next time.
local function review_death(s)
    local lasted = memory.out_since ~= nil and os.time() - memory.out_since or nil
    memory.end_trip(s)
    local left = bag.potion_count(s, "hp")
    if left > 5 or (lasted ~= nil and lasted < SHORT_TRIP) then
        if s.party ~= nil then
            tell_hard(s.map)
        else
            memory.deaths[s.map] = (memory.deaths[s.map] or 0) + 1
        end
        log(string.format("died on %d after %ss with %d potions: too hard", s.map, tostring(lasted), left))
    elseif lasted ~= nil then
        memory.supply.hp = math.min(memory.supply.hp + 30, 300)
        log(string.format("died on %d out of potions after %ds: carry %d", s.map, lasted, memory.supply.hp))
    else
        log(string.format("died on %d on the way with %d potions", s.map, left))
    end
end

-- A death is reviewed; coming back to town ends a trip out.
function memory.observe(s)
    if s.events.dead then
        review_death(s)
    end
    if town_of(s.map) ~= nil then
        memory.end_trip(s)
    end
end

return memory
