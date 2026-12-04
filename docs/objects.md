# Names, labels, Service, ServiceAccount, HTTPRoute, ServiceMonitor, MCPServer and network policies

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
| `helm-mcp-lib.networkPolicy` | the `networking.k8s.io/v1` NetworkPolicy while `networkPolicy.enabled` |
| `helm-mcp-lib.ciliumNetworkPolicy` | the `cilium.io/v2` CiliumNetworkPolicy while `ciliumNetworkPolicy.enabled` |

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

A rule's `timeouts` are Gateway API's own (`request`, `backendRequest`, Standard
since v1.2), in place of a gateway's own policy such as Envoy Gateway's
BackendTrafficPolicy. `0s` turns a timeout off, for MCP responses that stream for
long:

```yaml
httpRoute:
  rules:
    - matches:
        - path:
            type: PathPrefix
            value: /
      timeouts:
        request: 0s
```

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
schema for each.

| Value | Default |
| --- | --- |
| `muster.mcpServer.enabled` | `false`; the cluster must serve `muster.giantswarm.io/v1alpha1` |
| `muster.mcpServer.name` | the chart's name, also the `muster.giantswarm.io/type` label |
| `muster.mcpServer.displayName` | none; the `ui.giantswarm.io/display-name` annotation |
| `muster.mcpServer.labels` | `{}`, after the library's labels |
| `muster.mcpServer.autoStart` | `true` |
| `muster.mcpServer.suspended` | `false` |
| `muster.mcpServer.timeout` | `0`, muster's default |
| `muster.mcpServer.description`, `toolPrefix`, `approval`, `family`, `headers`, `headersFrom`, `requestMeta`, `progress` | none |
| `mcp.path` | `/mcp` |

`spec.auth` renders while `oauth.enabled`:

| Value | Default |
| --- | --- |
| `muster.mcpServer.auth.type` | `oauth` |
| `muster.mcpServer.auth.forwardToken` | `true`; not rendered while `authorizationServer` or `tokenExchange.enabled` is set, which the CRD does not combine with it |
| `muster.mcpServer.auth.requiredAudiences` | `global.identity.kubernetes.audiences` |
| `muster.mcpServer.auth.forwardIdentity` | `false` |
| `muster.mcpServer.auth.providerApps`, `authorizationServer`, `grantScope`, `principalAudience`, `tokenExchange`, `sigv4` | none |

[`schemas/musterMCPServer.schema.json`](../helm/helm-mcp-lib/schemas/musterMCPServer.schema.json)
and [`schemas/mcp.schema.json`](../helm/helm-mcp-lib/schemas/mcp.schema.json) describe
each key:

```yaml
mcp: {}  # @schema $ref: https://raw.githubusercontent.com/giantswarm/helm-mcp-lib/<version>/helm/helm-mcp-lib/schemas/mcp.schema.json; skipProperties: true

muster:
  mcpServer: {}  # @schema $ref: https://raw.githubusercontent.com/giantswarm/helm-mcp-lib/<version>/helm/helm-mcp-lib/schemas/musterMCPServer.schema.json; skipProperties: true
```

## NetworkPolicy and CiliumNetworkPolicy

Two blocks, one per API, as in other Giant Swarm charts: `networkPolicy` renders a
`networking.k8s.io/v1` NetworkPolicy, `ciliumNetworkPolicy` a `cilium.io/v2`
CiliumNetworkPolicy. Their `ingress` and `egress` items are that API's own rules,
written as given. Both select the server's pods and admit nothing else.

The library always adds what every pod needs:

- egress to DNS, the `kube-dns`, `coredns` and `k8s-dns-node-cache` pods in
  `kube-system` on 53 and 1053, through Cilium's DNS proxy in the Cilium policy, so
  `toFQDNs` rules resolve;
- in the Cilium policy, ingress from the `host` and `remote-node` entities on the
  container port named `http`, where the kubelet's probes come from: a server's
  probes are served on that port. A NetworkPolicy does not select the node.

The default `ingress` admits the platform's callers: muster and agentgateway in the
release namespace on the container port named `http`, and alloy-metrics in
`kube-system` on the port named `metrics`. A chart's own list replaces it, and an
empty list admits no one. `egress` is empty by default: each server lists the
identity provider, the Kubernetes API, its OTLP collector and anything else it calls.

| Value | Default |
| --- | --- |
| `networkPolicy.enabled` | `false` |
| `networkPolicy.ingress` | the platform's callers, as `NetworkPolicyIngressRule`s |
| `networkPolicy.egress` | `[]` |
| `ciliumNetworkPolicy.enabled` | `true`; the cluster must serve `cilium.io/v2` |
| `ciliumNetworkPolicy.ingress` | the platform's callers, as CiliumNetworkPolicy ingress rules |
| `ciliumNetworkPolicy.egress` | `[]` |

A Kubernetes API server on the control-plane nodes is reached with `toEntities:
[kube-apiserver]` in the Cilium policy. Unless Cilium runs with
`policy-cidr-match-mode: nodes`, an `ipBlock` does not match it.

```yaml
ciliumNetworkPolicy:
  egress:
    - toEntities:
        - kube-apiserver
    - toFQDNs:
        - matchName: dex.example.com
      toPorts:
        - ports:
            - port: "443"
              protocol: TCP
```

[`schemas/networkPolicy.schema.json`](../helm/helm-mcp-lib/schemas/networkPolicy.schema.json)
and [`schemas/ciliumNetworkPolicy.schema.json`](../helm/helm-mcp-lib/schemas/ciliumNetworkPolicy.schema.json)
describe each key. A NetworkPolicy rule is checked against the Kubernetes schema
the charts pin (v1.33.1), a CiliumNetworkPolicy rule against the CRD of the oldest
Cilium the fleet runs (v1.20.2), so a field newer than that is refused until the
pin moves:

```yaml
networkPolicy: {}  # @schema $ref: https://raw.githubusercontent.com/giantswarm/helm-mcp-lib/<version>/helm/helm-mcp-lib/schemas/networkPolicy.schema.json; skipProperties: true

ciliumNetworkPolicy: {}  # @schema $ref: https://raw.githubusercontent.com/giantswarm/helm-mcp-lib/<version>/helm/helm-mcp-lib/schemas/ciliumNetworkPolicy.schema.json; skipProperties: true
```
