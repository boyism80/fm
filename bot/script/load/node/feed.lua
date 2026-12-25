local bag = require("lib.bag")
local hunt = require("node.hunt")
local travel = require("lib.travel")

local feed = { name = "feed" }

local function cheapest(s, town)
    local least = nil
    for _, sh in ipairs(shops(town)) do
        for id, price in pairs(sh.items) do
            if s.pet.foods[id] ~= nil and price > 0 and (least == nil or price < least) then
                least = price
            end
        end
    end
    return least
end

local function food_town(s)
    if s.pet == nil or bag.food(s) >= s.pet.hunger * bag.STOCK then
        return nil
    end
    local here, home = town_of(s.map), hunt.ground.town
    for _, town in ipairs(s.pet.towns) do
        if town == here or town == home then
            return nil
        end
    end
    local budget = s.meso - bag.kept(s)
    local best, best_time = nil, nil
    for _, town in ipairs(s.pet.towns) do
        local price = cheapest(s, town)
        local seconds = price ~= nil and price <= budget and travel.seconds(s, town, town) or nil
        if seconds ~= nil and (best == nil or seconds < best_time) then
            best, best_time = town, seconds
        end
    end
    return best
end

feed.when = function(s)
    return food_town(s) ~= nil
end

feed.act = function(s)
    local town = food_town(s)
    local order = { kind = "go", map = town, town = town, why = "town.pet_food" }
    if blocked(order) then
        return { kind = "hold" }, "town.pet_food.stuck"
    end
    return order, "town.pet_food"
end

return feed
