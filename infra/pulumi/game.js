const registry = require("./registry");
const { ADDRESS, nodePort, read, mounted } = require("./config");
const { server } = require("./server");

const CHANNELS = [0, 1, 2, 3];

// setup makes the servers of the game from the images of this commit. A client is told the address of the login server by
// its own settings, and those of the channels and the cash shop by internal's config.
function setup(namespace, store) {
    const resources = (memory, limit) => ({ requests: { cpu: "500m", memory }, limits: { memory: limit } });

    const internalConfig = store.at(read("services/internal/config.yaml"));
    internalConfig.rabbitmq = store.rabbitmq;
    for (const world of Object.values(internalConfig.game_servers.worlds)) {
        for (const place of [...world.channels, ...(world.cash_shops ?? [])]) {
            place.host = ADDRESS;
            place.port = nodePort(place.port);
        }
    }
    const internal = server(
        "internal",
        namespace,
        {
            image: registry.image("internal"),
            port: internalConfig.grpc.port,
            ...mounted("internal", "internal.yaml", internalConfig, namespace),
            resources: resources("512Mi", "4Gi"),
        },
        store.resources,
    );
    server(
        "ranking",
        namespace,
        {
            image: registry.image("ranking"),
            ...mounted("ranking", "ranking.yaml", store.at(read("services/ranking/config.yaml")), namespace),
            resources: resources("256Mi", "4Gi"),
        },
        internal,
    );

    const front = (name, image, file, config) => {
        config.internal.host = "internal";
        if (config.rabbitmq) config.rabbitmq = store.rabbitmq;
        server(
            name,
            namespace,
            {
                image: registry.image(image),
                port: config.port,
                open: true,
                ...mounted(name, file, config, namespace),
                resources: resources("1Gi", "8Gi"),
            },
            internal,
        );
    };
    front("login", "login", "login.yaml", read("config/login.yaml"));
    front("cash-0", "cash", "cashshop.yaml", read("config/dev/cashshop-0.yaml"));
    for (const channel of CHANNELS) {
        const config = read("config/game.yaml");
        config.port += channel;
        config.channel_id = channel;
        front(`game-${channel}`, "game", "game.yaml", config);
    }
}

module.exports = { setup };
