# Security contexts, probes and the MCP origin policy

Every template takes the root context and fills the server's Deployment:

```yaml
spec:
  template:
    spec:
      securityContext:
        {{- include "helm-mcp-lib.podSecurityContext" . | nindent 8 }}
      containers:
        - name: server
          ports:
            - name: http
              containerPort: 8080
          securityContext:
            {{- include "helm-mcp-lib.securityContext" . | nindent 12 }}
          {{- include "helm-mcp-lib.probes" . | nindent 10 }}
          env:
            {{- include "helm-mcp-lib.oauth.env" . | nindent 12 }}
            {{- include "helm-mcp-lib.mcp.env" . | nindent 12 }}
```

| Template | Renders |
| --- | --- |
| `helm-mcp-lib.podSecurityContext` | the pod's `securityContext`, from `podSecurityContext` |
| `helm-mcp-lib.securityContext` | the server container's `securityContext`, from `securityContext` |
| `helm-mcp-lib.probes` | the container's `livenessProbe`, `readinessProbe` and `startupProbe`, from the values of the same names |
| `helm-mcp-lib.mcp.env` | `MCP_ALLOWED_HOSTS` and `MCP_ALLOWED_ORIGINS` for mcp-toolkit's `httpx.OriginPolicyFromEnv`, each only while set |

The keys and their merge follow `helm create`: each value is the Kubernetes
object of the same name, merged over the library's default, so a chart sets only
what differs.

## Security contexts

The defaults pass the restricted Pod Security Standard:

| Value | Default |
| --- | --- |
| `podSecurityContext` | `fsGroup: 1000`, `runAsNonRoot: true`, `seccompProfile.type: RuntimeDefault` |
| `securityContext` | `allowPrivilegeEscalation: false`, `readOnlyRootFilesystem: true`, `runAsNonRoot: true`, `capabilities.drop: [ALL]`, `seccompProfile.type: RuntimeDefault` |

No user ID is set: the image's numeric `USER` applies (65532 in the distroless
images, 1000 in the managers'), and `runAsNonRoot` refuses an image that runs as
root. An image whose `USER` is a name needs `runAsUser` and `runAsGroup` set to
its IDs. `fsGroup` is added to the server's groups whatever its user, so it reads
the mounted Secret files, which are 0440; a chart overrides it like any other
key.

## Probes

mcp-toolkit's `health` package serves `/healthz` and `/readyz`, on the container
port named `http`:

| Value | Default |
| --- | --- |
| `livenessProbe` | `/healthz`, every 10 seconds, 5 second timeout, 3 failures |
| `readinessProbe` | `/readyz`, every 10 seconds, 5 second timeout, 3 failures |
| `startupProbe` | `/healthz`, every 10 seconds, 5 second timeout, 33 failures: 330 seconds to start |

A probe that sets `exec`, `tcpSocket` or `grpc` uses that handler in place of the
default `httpGet`.

## MCP origin policy

| Value | Default |
| --- | --- |
| `mcp.allowedHosts` | `[]` |
| `mcp.allowedOrigins` | `[]` |

mcp-toolkit refuses a request whose `Host` is not the server's. With no
`allowedHosts`, only a request on a loopback listener has its `Host` checked.
With any listed, every request's `Host` must be one of them or a loopback host,
including the Service name muster calls. List the public host when a proxy in the
pod forwards to a loopback listener and keeps the original `Host`.

`allowedOrigins` are browser origins, `scheme://host[:port]` with scheme `http` or
`https`, that may call the server cross-origin. The render refuses any other form.

## Schemas

[`podSecurityContext`](../helm/helm-mcp-lib/schemas/podSecurityContext.schema.json),
[`securityContext`](../helm/helm-mcp-lib/schemas/securityContext.schema.json),
[`livenessProbe`](../helm/helm-mcp-lib/schemas/livenessProbe.schema.json),
[`readinessProbe`](../helm/helm-mcp-lib/schemas/readinessProbe.schema.json) and
[`startupProbe`](../helm/helm-mcp-lib/schemas/startupProbe.schema.json) are the
Kubernetes schemas the charts pin (v1.33.1), with the library's default. The `mcp`
keys are in [`mcp.schema.json`](../helm/helm-mcp-lib/schemas/mcp.schema.json).

```yaml
podSecurityContext: {}  # @schema $ref: https://raw.githubusercontent.com/giantswarm/helm-mcp-lib/<version>/helm/helm-mcp-lib/schemas/podSecurityContext.schema.json; skipProperties: true
securityContext: {}  # @schema $ref: https://raw.githubusercontent.com/giantswarm/helm-mcp-lib/<version>/helm/helm-mcp-lib/schemas/securityContext.schema.json; skipProperties: true
livenessProbe: {}  # @schema $ref: https://raw.githubusercontent.com/giantswarm/helm-mcp-lib/<version>/helm/helm-mcp-lib/schemas/livenessProbe.schema.json; skipProperties: true
readinessProbe: {}  # @schema $ref: https://raw.githubusercontent.com/giantswarm/helm-mcp-lib/<version>/helm/helm-mcp-lib/schemas/readinessProbe.schema.json; skipProperties: true
startupProbe: {}  # @schema $ref: https://raw.githubusercontent.com/giantswarm/helm-mcp-lib/<version>/helm/helm-mcp-lib/schemas/startupProbe.schema.json; skipProperties: true
```
