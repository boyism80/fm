local bag = require("lib.bag")
local memory = require("lib.memory")
local travel = require("lib.travel")
local hunt = require("node.hunt")
local upkeep = require("node.upkeep")

function observe(s)
    upkeep.observe(s)
    memory.observe(s)
    hunt.observe(s)
    travel.observe(s)
end

function lines(s)
    return bag.lines(s)
end

rules = { go = travel.step }

local voyage = require("node.voyage")
voyage.children = {
    require("node.deck"),
    require("node.aboard"),
}

hunt.children = {
    upkeep,
    require("node.feed"),
    require("node.ration"),
    require("node.back"),
    require("node.go"),
    require("node.field"),
}

tree = {
    name = "root",
    children = {
        require("node.revive"),
        {
            name = "alive",
            reflexes = require("reflexes"),
            children = {
                voyage,
                hunt,
                require("node.choose"),
            },
        },
    },
}
