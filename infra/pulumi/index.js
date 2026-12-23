const k8s = require("@pulumi/kubernetes");
const registry = require("./registry");
const store = require("./store");
const game = require("./game");
const bot = require("./bot");

const namespace = new k8s.core.v1.Namespace("fm-namespace", {
    metadata: { name: "fm" },
});

const registryResources = registry.setup(namespace);
game.setup(namespace, store.setup(namespace, registryResources));
bot.setup(namespace, registryResources);
