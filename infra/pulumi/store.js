const k8s = require("@pulumi/kubernetes");
const random = require("@pulumi/random");
const { server } = require("./server");

const VHOST = "/fm";

// password is made once and kept in the stack.
function password(name) {
    return new random.RandomPassword(`${name}-password`, { length: 32, special: false }).result;
}

// setup makes the database, the cache and the message broker. Only the database holds what cannot be made again: its files
// are in /mnt/fm/postgres of the node, and stay there when the stack goes.
function setup(namespace, dependsOn) {
    const passwords = { postgres: password("postgres"), redis: password("redis"), rabbitmq: password("rabbitmq") };
    const secret = new k8s.core.v1.Secret("store", {
        metadata: { name: "store", namespace: namespace.metadata.name },
        stringData: passwords,
    });
    const from = (key) => ({ valueFrom: { secretKeyRef: { name: secret.metadata.name, key } } });
    const run = (name, spec) => server(name, namespace, { service: true, ...spec }, dependsOn);

    const resources = [
        ...run("postgres", {
            image: "postgres:18",
            port: 5432,
            env: [
                { name: "POSTGRES_USER", value: "fm" },
                { name: "POSTGRES_DB", value: "fm" },
                { name: "POSTGRES_PASSWORD", ...from("postgres") },
            ],
            // While the image makes the database its server listens on no network address.
            probe: { exec: { command: ["pg_isready", "-h", "127.0.0.1", "-U", "fm"] } },
            volumes: [{ name: "data", hostPath: { path: "/mnt/fm/postgres", type: "DirectoryOrCreate" } }],
            volumeMounts: [{ name: "data", mountPath: "/var/lib/postgresql" }],
            resources: { requests: { cpu: "500m", memory: "512Mi" }, limits: { memory: "4Gi" } },
        }),
        ...run("redis", {
            image: "redis:7.4-alpine",
            port: 6379,
            args: ["redis-server", "--save", "", "--requirepass", "$(REDIS_PASSWORD)"],
            env: [{ name: "REDIS_PASSWORD", ...from("redis") }],
            resources: { requests: { cpu: "200m", memory: "128Mi" }, limits: { memory: "2Gi" } },
        }),
        ...run("rabbitmq", {
            image: "rabbitmq:4-alpine",
            port: 5672,
            env: [
                { name: "RABBITMQ_DEFAULT_USER", value: "fm" },
                { name: "RABBITMQ_DEFAULT_PASS", ...from("rabbitmq") },
                { name: "RABBITMQ_DEFAULT_VHOST", value: VHOST },
            ],
            resources: { requests: { cpu: "200m", memory: "256Mi" }, limits: { memory: "2Gi" } },
        }),
    ];

    // at points the databases and the caches of a config, which are all the same ones, at these.
    const at = (config) => {
        const each = (stores, place) => {
            Object.assign(stores.unified, place);
            for (const world of Object.values(stores.worlds)) {
                for (const shard of [world.global, ...world.data]) Object.assign(shard, place);
            }
        };
        each(config.postgresql, { host: "postgres", password: passwords.postgres });
        each(config.redis, { host: "redis", password: passwords.redis });
        return config;
    };
    const rabbitmq = { ip: "rabbitmq", port: 5672, uid: "fm", pwd: passwords.rabbitmq, vhost: VHOST };
    return { resources, at, rabbitmq };
}

module.exports = { setup };
