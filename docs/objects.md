# Names, labels, Service, ServiceAccount, HTTPRoute, ServiceMonitor and MCPServer

Every template takes the root context.

| Template | Renders |
| --- | --- |
| `helm-mcp-lib.name` | `nameOverride`, else the chart's name |
| `helm-mcp-lib.fullname` | `fullnameOverride`, else the release name when it holds the chart's name, else `<release>-<name>` |
| `helm-mcp-lib.selectorLabels` | `app.kubernetes.io/name` and `app.kubernetes.io/instance` |
| `helm-mcp-lib.labels` | the selector labels, `app.kubernetes.io/version`, `app.kubernetes.io/managed-by`, `helm.sh/chart`, and `application.giantswarm.io/team` from the chart's `io.giantswarm.application.team` annotation |
| `helm-mcp-lib.service` | the Service, from `service` and `observability.metrics` |
| `helm-mcp-lib.serviceAccount` | the ServiceAccount while `serviceAccount.create` |
| `helm-mcp-lib.serviceAccountName` | the name the pod runs as |
| `helm-mcp-lib.httpRoute` | the Gateway API HTTPRoute while `httpRoute.enabled` |
| `helm-mcp-lib.serviceMonitor` | the Prometheus Operator ServiceMonitor, from `observability.metrics` |
| `helm-mcp-lib.musterMCPServer` | muster's MCPServer while `muster.mcpServer.enabled`, from `muster.mcpServer`, `mcp.path` and `oauth.enabled` |

A server chart's templates are one line each:

```yaml
# templates/service.yaml
{{ include "helm-mcp-lib.service" . }}
```

```yaml
# templates/serviceaccount.yaml
{{ include "helm-mcp-lib.serviceAccount" . }}
```

and its Deployment uses the names and labels:

```yaml
metadata:
  name: {{ include "helm-mcp-lib.fullname" . }}
  labels:
    {{- include "helm-mcp-lib.labels" . | nindent 4 }}
spec:
  selector:
    matchLabels:
      {{- include "helm-mcp-lib.selectorLabels" . | nindent 6 }}
  template:
    metadata:
      labels:
        {{- include "helm-mcp-lib.labels" . | nindent 8 }}
    spec:
      serviceAccountName: {{ include "helm-mcp-lib.serviceAccountName" . }}
      containers:
        - name: server
          ports:
            - name: http
              containerPort: 8080
            - name: metrics
              containerPort: 9464
```

A Deployment's selector cannot change, so a chart that moves to these templates
keeps its pods only if its selector was already `app.kubernetes.io/name` and
`app.kubernetes.io/instance` with the same values.

## Service

The Service targets the container ports named `http` and `metrics`, then appends
`service.extraPorts` as written.

| Value | Default |
| --- | --- |
| `service.type` | `ClusterIP` |
| `service.port` | `8080` |
| `service.extraPorts` | `[]` |
| `observability.metrics.enabled` | `true` |
| `observability.metrics.port` | `9464` |

[`schemas/service.schema.json`](../helm/helm-mcp-lib/schemas/service.schema.json) and
[`schemas/metrics.schema.json`](../helm/helm-mcp-lib/schemas/metrics.schema.json)
describe each key. A chart declares them in its `values.yaml`:

```yaml
service: {}  # @schema $ref: https://raw.githubusercontent.com/giantswarm/helm-mcp-lib/<version>/helm/helm-mcp-lib/schemas/service.schema.json; skipProperties: true

observability:
  metrics: {}  # @schema $ref: https://raw.githubusercontent.com/giantswarm/helm-mcp-lib/<version>/helm/helm-mcp-lib/schemas/metrics.schema.json; skipProperties: true
```

## ServiceAccount

| Value | Default |
| --- | --- |
| `serviceAccount.create` | `true` |
| `serviceAccount.name` | `""`: the fullname while `create`, else `default` |
| `serviceAccount.annotations` | `{}` |
| `serviceAccount.automount` | `false` |

`automount` sets the ServiceAccount's own `automountServiceAccountToken`, as in
`helm create`. A server that calls the Kubernetes API sets
`automountServiceAccountToken` in its pod spec, which takes precedence.

[`schemas/serviceAccount.schema.json`](../helm/helm-mcp-lib/schemas/serviceAccount.schema.json)
describes each key:

```yaml
serviceAccount: {}  # @schema $ref: https://raw.githubusercontent.com/giantswarm/helm-mcp-lib/<version>/helm/helm-mcp-lib/schemas/serviceAccount.schema.json; skipProperties: true
```

## HTTPRoute

Each of `httpRoute.rules`, with its `matches` and `filters` as in `helm create`, sends
requests to the Service's `http` port; the library adds the `backendRefs`.
Without its own `parentRefs` it attaches to the platform's Gateway,
`global.gatewayApi.parentRefs`, and without its own `hostnames` it matches
`<fullname>.<global.domain>`, the host the OAuth issuer defaults to.

| Value | Default |
| --- | --- |
| `httpRoute.enabled` | `false` |
| `httpRoute.parentRefs` | `global.gatewayApi.parentRefs`; one of the two is required while enabled |
| `httpRoute.hostnames` | `<fullname>.<global.domain>` when `global.domain` is set, else none (the listener's) |
| `httpRoute.rules` | one rule matching the `PathPrefix` `/` |
| `httpRoute.annotations` | `{}` |
| `httpRoute.labels` | `{}`, after the library's labels |

[`schemas/httpRoute.schema.json`](../helm/helm-mcp-lib/schemas/httpRoute.schema.json)
describes each key:

```yaml
httpRoute: {}  # @schema $ref: https://raw.githubusercontent.com/giantswarm/helm-mcp-lib/<version>/helm/helm-mcp-lib/schemas/httpRoute.schema.json; skipProperties: true
```

## ServiceMonitor

Prometheus scrapes `/metrics` on the Service's `metrics` port. The ServiceMonitor sits
in the metrics block it scrapes, as in ingress-nginx and argo-cd, at the path of the
platform's `global.observability.metrics.serviceMonitor.enabled`. Nothing renders
while `observability.metrics.enabled` is false.

| Value | Default |
| --- | --- |
| `observability.metrics.serviceMonitor.enabled` | `false`; the cluster must serve `monitoring.coreos.com/v1` |
| `observability.metrics.serviceMonitor.interval` | `60s`, the fleet's interval; empty uses Prometheus's |
| `observability.metrics.serviceMonitor.labels` | `observability.giantswarm.io/tenant: giantswarm` |

The tenant label is required: Mimir routes the series by it, and a monitor without
it writes to no tenant.

[`schemas/metrics.schema.json`](../helm/helm-mcp-lib/schemas/metrics.schema.json)
describes each key.

## muster MCPServer

The MCPServer registers the server with muster: `type: streamable-http` and `url:
http://<fullname>.<namespace>.svc.cluster.local:<service.port><mcp.path>` come from
the library. Every other field of `muster.mcpServer` is the
[MCPServer](https://github.com/giantswarm/muster) spec field of the same name, written
as given; muster's CRD validates them, and the values schema carries the CRD's own
schema for each. `args`, `command` and `env` are left out because they configure a
stdio server, and `meta` because `requestMeta` replaces it.

| Value | Default |
| --- | --- |
| `muster.mcpServer.enabled` | `false`; the cluster must serve `muster.giantswarm.io/v1alpha1` |
| `muster.mcpServer.name` | the chart's name, also the `muster.giantswarm.io/type` label |
| `muster.mcpServer.displayName` | none; the `ui.giantswarm.io/display-name` annotation |
| `muster.mcpServer.labels` | `{}`, after the library's labels |
| `muster.mcpServer.autoStart` | `true` |
| `muster.mcpServer.suspended` | `false` |
| `muster.mcpServer.timeout` | `0`, muster's default |
| `muster.mcpServer.description`, `toolPrefix`, `approval`, `family`, `headers`, `headersFrom`, `requestMeta`, `progress` | left out |
| `mcp.path` | `/mcp` |

`spec.auth` renders while `oauth.enabled`:

| Value | Default |
| --- | --- |
| `muster.mcpServer.auth.type` | `oauth` |
| `muster.mcpServer.auth.forwardToken` | `true`; left out while `authorizationServer` or `tokenExchange.enabled` is set, which the CRD does not combine with it |
| `muster.mcpServer.auth.requiredAudiences` | `global.identity.kubernetes.audiences` |
| `muster.mcpServer.auth.forwardIdentity` | `false` |
| `muster.mcpServer.auth.providerApps`, `authorizationServer`, `grantScope`, `principalAudience`, `tokenExchange`, `sigv4` | left out |

[`schemas/musterMCPServer.schema.json`](../helm/helm-mcp-lib/schemas/musterMCPServer.schema.json)
and [`schemas/mcp.schema.json`](../helm/helm-mcp-lib/schemas/mcp.schema.json) describe
each key:

```yaml
mcp: {}  # @schema $ref: https://raw.githubusercontent.com/giantswarm/helm-mcp-lib/<version>/helm/helm-mcp-lib/schemas/mcp.schema.json; skipProperties: true

muster:
  mcpServer: {}  # @schema $ref: https://raw.githubusercontent.com/giantswarm/helm-mcp-lib/<version>/helm/helm-mcp-lib/schemas/musterMCPServer.schema.json; skipProperties: true
```
