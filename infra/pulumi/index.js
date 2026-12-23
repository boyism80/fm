const k8s = require("@pulumi/kubernetes");
const registry = require("./registry");
const measurer = require("./measurer");

const namespace = new k8s.core.v1.Namespace("fm-namespace", {
    metadata: { name: "fm" },
});

const registryResources = registry.setup(namespace);
measurer.setup(namespace, registryResources);
