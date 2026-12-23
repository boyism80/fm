const k8s = require("@pulumi/kubernetes");

const REGISTRY = "ghcr.io";
const OWNER = "boyism80";
const SECRET_NAME = "ghcr-pull";

function need(name) {
    const value = process.env[name];
    if (!value) throw new Error(`${name} is empty.`);
    return value;
}

// image names an image as the build of this commit pushed it (.github/workflows/build.yml).
function image(name) {
    return `${REGISTRY}/${OWNER}/fm-assets/${name}:${need("IMAGE_TAG")}`;
}

// The images hold the WZ data and are private: GHCR_PULL_TOKEN is a token with read:packages.
function setup(namespace) {
    const auth = Buffer.from(`${OWNER}:${need("GHCR_PULL_TOKEN")}`).toString("base64");
    const secret = new k8s.core.v1.Secret(SECRET_NAME, {
        metadata: { name: SECRET_NAME, namespace: namespace.metadata.name },
        type: "kubernetes.io/dockerconfigjson",
        stringData: { ".dockerconfigjson": JSON.stringify({ auths: { [REGISTRY]: { auth } } }) },
    });
    return [secret];
}

module.exports = { image, imagePullSecrets: [{ name: SECRET_NAME }], setup };
