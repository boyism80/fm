const pulumi = require("@pulumi/pulumi");
const k8s = require("@pulumi/kubernetes");
const registry = require("./registry");

const labels = { app: "measurer" };

// The measurers: a bot on each EPYC node that stays connected to the bot dashboard and plays the measurements started
// there. The dashboard sends the bot itself as a measurement starts, so the image matters only for the WZ data and for
// bot/cluster.
function setup(namespace, dependsOn) {
    const config = new pulumi.Config();
    const secret = new k8s.core.v1.Secret(
        "measurer",
        {
            // Without a name of its own it gets a new one as it changes, which has the measurers start again with it.
            metadata: { namespace: namespace.metadata.name },
            stringData: {
                // The dashboard's address for agents (ws://host:8091), and its FM_BOT_TOKEN.
                FM_MASTER: config.requireSecret("botMaster"),
                FM_BOT_TOKEN: config.requireSecret("botToken"),
            },
        },
        { dependsOn },
    );

    const daemonSet = new k8s.apps.v1.DaemonSet(
        "measurer",
        {
            metadata: { name: "measurer", namespace: namespace.metadata.name },
            spec: {
                selector: { matchLabels: labels },
                template: {
                    metadata: { labels },
                    spec: {
                        nodeSelector: { cpu: "epyc" },
                        automountServiceAccountToken: false,
                        // What it plays is kept nowhere but at the dashboard.
                        terminationGracePeriodSeconds: 1,
                        imagePullSecrets: registry.imagePullSecrets,
                        containers: [
                            {
                                name: "measurer",
                                image: registry.image("bot"),
                                args: [
                                    "-mode",
                                    "measurer",
                                    "-master",
                                    "$(FM_MASTER)",
                                    "-name",
                                    "$(NODE_NAME)",
                                    "-wz",
                                    "/fm/resources/wz",
                                ],
                                env: [{ name: "NODE_NAME", valueFrom: { fieldRef: { fieldPath: "spec.nodeName" } } }],
                                envFrom: [{ secretRef: { name: secret.metadata.name } }],
                                // It plays as many runs at a time as its CPU limit; the low request gives way to the node's other pods.
                                resources: {
                                    requests: { cpu: "100m", memory: "4Gi" },
                                    limits: { cpu: "112", memory: "32Gi" },
                                },
                            },
                        ],
                    },
                },
            },
        },
        { dependsOn },
    );
    return [secret, daemonSet];
}

module.exports = { setup };
