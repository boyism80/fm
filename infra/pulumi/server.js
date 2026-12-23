const k8s = require("@pulumi/kubernetes");
const registry = require("./registry");
const { NODE, nodePort } = require("./config");

// server runs one pod of a program on NODE. The one before it ends first, as they would share the data.
// The other pods connect to its port at its name, and where it is open the computers of this network do at the node port.
function server(name, namespace, { image, port, open, probe, volumes, ...container }, dependsOn) {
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
                                ports: port && [{ containerPort: port }],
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
    if (!port) return [deployment];
    const service = new k8s.core.v1.Service(
        name,
        {
            metadata,
            spec: {
                type: open ? "NodePort" : "ClusterIP",
                selector: labels,
                ports: [{ port, nodePort: open ? nodePort(port) : undefined }],
            },
        },
        { dependsOn },
    );
    return [deployment, service];
}

module.exports = { server };
