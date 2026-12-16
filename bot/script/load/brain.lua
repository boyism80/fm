-- Load bot brain: the activity tree (`tree`) leads from the snapshot s to one action and the branch that chose it,
-- after `observe(s)` takes in what happened. The nodes live in node/, what they share in lib/, and the reflexes in
-- reflexes.lua; each module's state is this bot's memory. World queries (grounds, route, walk_time, shops,
-- scroll_town, item, skill, zone, spot, return_map, blocked, log) come from Go. The tree is documented in
-- docs/bot-brain.ko.md.

local bag = require("lib.bag")
local memory = require("lib.memory")
local travel = require("lib.travel")
local hunt = require("node.hunt")
local upkeep = require("node.upkeep")

-- What every decision takes in before anything acts, so an event is not lost to a reflex that acts first.
function observe(s)
    upkeep.observe(s)
    memory.observe(s)
    hunt.observe(s)
    travel.observe(s)
end

-- The drink lines Go's hunt asks the brain again below (bag.lines), told with every decision.
function lines(s)
    return bag.lines(s)
end

-- The rules Go's executors ask as they run an order: a travel order asks `go` for each step.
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

-- The activity tree: Go descends it from the root on every decision (see `Brain.Decide`). A dead bot revives; a
-- living one keeps its reflexes over whatever it is doing: a voyage, the hunt on its ground, or choosing one.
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
