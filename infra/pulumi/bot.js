const pulumi = require("@pulumi/pulumi");
const k8s = require("@pulumi/kubernetes");
const registry = require("./registry");
const { ADDRESS, read } = require("./config");
const { server } = require("./server");

const PORT = 8090;

// setup makes the bot dashboard and its workers. What they run is the code pushed to the dashboard (tools/push-bot.bat), so
// the image matters only for the WZ data and for bot/cluster.
function setup(namespace, dependsOn) {
    const secret = new k8s.core.v1.Secret("bot-token", {
        // Without a name of its own it gets a new one as it changes, which has the pods start again with it.
        metadata: { namespace: namespace.metadata.name },
        stringData: { FM_BOT_TOKEN: new pulumi.Config().requireSecret("botToken") },
    });
    const image = registry.image("bot");
    const envFrom = [{ secretRef: { name: secret.metadata.name } }];

    // The runs, the pushed code and the measurements are in /mnt/fm/dashboard of the node.
    const dashboard = server(
        "dashboard",
        namespace,
        {
            image,
            port: PORT,
            open: true,
            service: true,
            args: ["-mode", "master", "-listen", `0.0.0.0:${PORT}`],
            envFrom,
            volumes: [{ name: "out", hostPath: { path: "/mnt/fm/dashboard", type: "DirectoryOrCreate" } }],
            volumeMounts: [{ name: "out", mountPath: "/fm/bot/out" }],
            resources: { requests: { cpu: "200m", memory: "1Gi" }, limits: { cpu: "16", memory: "32Gi" } },
        },
        dependsOn,
    );

    // worker keeps one worker of a job on each node the selector picks.
    const worker = (name, job, nodeSelector, resources, args = []) => {
        const labels = { app: name };
        new k8s.apps.v1.DaemonSet(
            name,
            {
                metadata: { name, namespace: namespace.metadata.name },
                spec: {
                    selector: { matchLabels: labels },
                    template: {
                        metadata: { labels },
                        spec: {
                            nodeSelector,
                            automountServiceAccountToken: false,
                            // What it does is kept nowhere but at the dashboard.
                            terminationGracePeriodSeconds: 1,
                            imagePullSecrets: registry.imagePullSecrets,
                            containers: [
                                {
                                    name,
                                    image,
                                    args: ["-mode", "worker", "-job", job, "-master", `ws://dashboard:${PORT}`, "-name", "$(NODE_NAME)", ...args],
                                    env: [{ name: "NODE_NAME", valueFrom: { fieldRef: { fieldPath: "spec.nodeName" } } }],
                                    envFrom,
                                    resources,
                                },
                            ],
                        },
                    },
                },
            },
            { dependsOn: dashboard },
        );
    };
    // It plays as many runs at a time as its CPU limit; the low request gives way to the node's other pods, the game's too.
    worker("measurer", "measure", { cpu: "epyc" }, { requests: { cpu: "100m", memory: "4Gi" }, limits: { cpu: "112", memory: "32Gi" } });
    // The suites run on the node the game does not.
    worker(
        "agent",
        "suites",
        { "kubernetes.io/hostname": "ubuntu-2" },
        { requests: { cpu: "200m", memory: "2Gi" }, limits: { cpu: "16", memory: "16Gi" } },
        ["--", "-login", `${ADDRESS}:${read("config/login.yaml").port}`],
    );
}

module.exports = { setup };
