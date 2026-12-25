const fs = require("fs");
const path = require("path");
const pulumi = require("@pulumi/pulumi");
const k8s = require("@pulumi/kubernetes");
const yaml = require("js-yaml");

const NODE = "ubuntu-1";
// Players and the computers of this network connect to this node of the cluster, at the node port of a server's port.
const ADDRESS = new pulumi.Config().require("host");

function nodePort(port) {
    return port + 22000;
}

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

module.exports = { NODE, ADDRESS, nodePort, read, mounted };
