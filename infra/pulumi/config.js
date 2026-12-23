const fs = require("fs");
const path = require("path");
const pulumi = require("@pulumi/pulumi");
const k8s = require("@pulumi/kubernetes");
const yaml = require("js-yaml");

// The node all but the bots run on: it holds the data, and players connect to its address.
const NODE = "ubuntu-1";
const ADDRESS = "192.168.0.181";

// read is a config of the repository, which the deployed one differs from only in where the others are.
function read(file) {
    return yaml.load(fs.readFileSync(path.join(__dirname, "../..", file), "utf8"));
}

// mounted puts a config, which may hold outputs, at /fm/config/<file>. The secret has no name of its own, so it gets a new
// one as the config changes and its pods start again with it.
function mounted(name, file, config, namespace) {
    const secret = new k8s.core.v1.Secret(`${name}-config`, {
        metadata: { namespace: namespace.metadata.name },
        stringData: { [file]: pulumi.secret(pulumi.output(config).apply((c) => yaml.dump(c, { noRefs: true }))) },
    });
    return {
        volumes: [{ name: "config", secret: { secretName: secret.metadata.name } }],
        volumeMounts: [{ name: "config", mountPath: "/fm/config", readOnly: true }],
    };
}

module.exports = { NODE, ADDRESS, read, mounted };
