const k8s = require("@pulumi/kubernetes");
const registry = require("./registry");
const { NODE } = require("./config");

// server runs one pod of a program on NODE. The one before it ends first, as they would share the port and the data.
//   open       opens its port on the node itself, for players and the computers of this network
//   service    lets the other pods connect to its port at its name
function server(name, namespace, { image, port, open, service, probe, volumes, ...container }, dependsOn) {
    const labels = { app: name };
    const metadata = { name, namespace: namespace.metadata.name };
    const deployment = new k8s.apps.v1.Deployment(
        name,
        {
            metadata,
            spec: {
                replicas: 1,
                strategy: { type: "Recreate" },
                selector: { matchLabels: labels },
                template: {
                    metadata: { labels },
                    spec: {
                        nodeSelector: { "kubernetes.io/hostname": NODE },
                        automountServiceAccountToken: false,
                        // Some images would read the variables of the services as settings.
                        enableServiceLinks: false,
                        imagePullSecrets: registry.imagePullSecrets,
                        volumes,
                        containers: [
                            {
                                name,
                                image,
                                ports: port && [{ containerPort: port, hostPort: open ? port : undefined }],
                                readinessProbe: port && { periodSeconds: 5, ...(probe ?? { tcpSocket: { port } }) },
                                ...container,
                            },
                        ],
                    },
                },
            },
        },
        { dependsOn },
    );
    if (!service) return [deployment];
    return [deployment, new k8s.core.v1.Service(name, { metadata, spec: { selector: labels, ports: [{ port }] } }, { dependsOn })];
}

module.exports = { server };
