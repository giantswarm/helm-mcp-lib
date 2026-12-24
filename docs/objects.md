# Names, labels, Service, ServiceAccount, HTTPRoute, ServiceMonitor, MCPServer and network policies

Every template takes the root context. The MCPServer and policy templates also
accept a dict with the root context as `ctx` and fields computed by the chart.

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

The Service targets the container ports named `http`, `mcp` when
`service.mcpPort` is set, and `metrics` when metrics are enabled. It then
appends `service.extraPorts` as written.

| Value | Default |
| --- | --- |
| `service.type` | `ClusterIP` |
| `service.port` | `8080` |
| `service.mcpPort` | unset, so MCP uses `service.port` |
| `service.extraPorts` | `[]` |
| `observability.metrics.enabled` | `true` |
| `observability.metrics.port` | `9464` |

Reserve the port name `mcp` and use a distinct Service port number across all
protocols when enabling `service.mcpPort`. Helm 3 merges Service ports by
number during upgrades.

The keys are part of helm-mcp-lib's `schemas/values.schema.json`, which a chart's
schema references at its root ([docs/schema.md](schema.md)).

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

The keys are part of helm-mcp-lib's `schemas/values.schema.json`, which a chart's
schema references at its root ([docs/schema.md](schema.md)).

## HTTPRoute

The library adds a `backendRefs` entry pointing at its Service to each rule.
Rules use `service.port` by default. Set `backendPort` on a rule to select
the Service port number explicitly. It must match `service.port` or a configured
`service.mcpPort`. For example, route MCP to the dedicated port and keep OAuth
metadata on the HTTP port when the application serves it there:

```yaml
service:
  port: 8080
  mcpPort: 8081
httpRoute:
  enabled: true
  rules:
    - matches:
        - path:
            type: Exact
            value: /mcp
      backendPort: 8081
    - matches:
        - path:
            type: PathPrefix
            value: /.well-known
```

With a dedicated MCP port, the default policies allow agentgateway in the
release namespace to reach the ports selected by the enabled library HTTPRoute.
They select gateway pods labelled `app.kubernetes.io/name: agentgateway`. Add an
explicit ingress rule for gateway pods in a different namespace or with different
labels. A chart-owned route to MCP also needs its own ingress rule, including
when upgrading from v0.11.0-rc.1.

Without its own `parentRefs` the route attaches to the platform's Gateway,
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
| `httpRoute.rules[].backendPort` | `service.port` |
| `httpRoute.annotations` | `{}` |
| `httpRoute.labels` | `{}`, after the library's labels |

The keys are part of helm-mcp-lib's `schemas/values.schema.json`, which a chart's
schema references at its root ([docs/schema.md](schema.md)).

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

The MCPServer registers a `streamable-http` endpoint with muster. Its URL is
`http://<fullname>.<release namespace>.svc.cluster.local:<port><mcp.path>`,
where the port is `service.mcpPort` if set and `service.port` otherwise. The
Service stays in the release namespace when the MCPServer is registered in a
different namespace. The values schema uses muster's CRD schema for configurable
[MCPServer](https://github.com/giantswarm/muster) spec fields.

| Value | Default |
| --- | --- |
| `muster.mcpServer.enabled` | `false`; the cluster must serve `muster.giantswarm.io/v1alpha1` |
| `muster.mcpServer.name` | the chart's name, also the `muster.giantswarm.io/type` label |
| `muster.mcpServer.namespace` | the release namespace |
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

A chart can pass computed `labels` and `auth` maps. The maps merge over
`muster.mcpServer.labels` and `muster.mcpServer.auth`, with computed fields
taking precedence on overlapping keys. An empty map clears the matching auth
field, including nested fields such as `authorizationServer.clientCredentialsSecretRef`.
An explicit empty `requiredAudiences` list in the
dict also skips the platform audience fallback.

```yaml
{{- $auth := dict "providerApps" (list "example-app") "requiredAudiences" (list "example-audience") -}}
{{ include "helm-mcp-lib.musterMCPServer" (dict "ctx" . "auth" $auth "labels" (dict "example.com/visibility" "internal")) }}
```

When OAuth is enabled and `muster.mcpServer.namespace` places the object outside
muster's own namespace, muster requires token and identity forwarding to be off
and required audiences to be empty. Token exchange, `family` and the `sigv4`
auth type are also restricted to muster's namespace. Clear any configured
`providerApps` as well, because provider grants require token or identity
forwarding. The dict below clears the platform audiences, provider Apps and
token exchange. See [muster's namespace validation](https://github.com/giantswarm/muster/blob/v5.78.0/internal/api/mcpserver_namespace.go#L203)
and [provider App validation](https://github.com/giantswarm/muster/blob/v5.78.0/internal/api/mcpserver.go#L588).

```yaml
{{- $auth := dict "forwardToken" false "forwardIdentity" false "requiredAudiences" (list) "providerApps" (list) "tokenExchange" (dict) -}}
{{ include "helm-mcp-lib.musterMCPServer" (dict "ctx" . "auth" $auth) }}
```

The keys are part of helm-mcp-lib's `schemas/values.schema.json`, which a chart's
schema references at its root ([docs/schema.md](schema.md)).

A chart registering remote servers passes a `registration` dict per server.
Supply `name`, `namespace`, `type`, `url`, `autoStart`, and the resolved
`labels`. Optional `annotations` and `displayName` configure metadata. The
other optional keys use the same names as `muster.mcpServer`. Pass the
resolved `auth` map when the registration configures authentication.

```yaml
{{- $server := dict "name" "remote-mcp" "namespace" .Release.Namespace "type" "streamable-http" "url" "https://mcp.example.com/mcp" "autoStart" true "labels" (dict "muster.giantswarm.io/type" "remote-mcp") -}}
{{ include "helm-mcp-lib.musterMCPServer" (dict "registration" $server) }}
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
- in the Cilium policy, ingress from the `host` entity on the container port named
  `http`: the kubelet probes a pod from its own node, and a server's probes are served
  on that port. `remote-node` (other nodes and their host-network pods) is not
  admitted. A NetworkPolicy does not select the node.

The default `ingress` selects muster and agentgateway in the release namespace.
With a shared port, both can reach `http`. With a dedicated MCP port, muster can
reach `mcp`, and agentgateway can reach the ports referenced by the enabled
library HTTPRoute. The default also admits alloy-metrics in `kube-system` on
`metrics`. A list in the values replaces the default list. `egress` is empty by
default, so each server can list the identity provider, Kubernetes API, OTLP
collector and any other destinations it calls.

| Value | Default |
| --- | --- |
| `networkPolicy.enabled` | `false` |
| `networkPolicy.ingress` | the platform's callers, as `NetworkPolicyIngressRule`s |
| `networkPolicy.egress` | `[]` |
| `ciliumNetworkPolicy.enabled` | `true`; the cluster must serve `cilium.io/v2` |
| `ciliumNetworkPolicy.ingress` | the platform's callers, as CiliumNetworkPolicy ingress rules |
| `ciliumNetworkPolicy.egress` | `[]` |

Both templates accept a dict with `ctx` and optional `ingress` and `egress`
lists. The computed rules follow the corresponding values rules. Use
`ingress: []` in the values to use the computed ingress alone, alongside the
library's kubelet rule in Cilium.

```yaml
{{- $ns := dict "matchLabels" (dict "kubernetes.io/metadata.name" "other") -}}
{{- $pods := dict "matchLabels" (dict "app.kubernetes.io/name" "muster") -}}
{{- $peer := dict "namespaceSelector" $ns "podSelector" $pods -}}
{{- $ingress := list (dict "from" (list $peer) "ports" (list (dict "port" "mcp" "protocol" "TCP"))) -}}
{{ include "helm-mcp-lib.networkPolicy" (dict "ctx" . "ingress" $ingress) }}
```

`helm-mcp-lib.networkPolicy.egressRule` renders the egress rule that reaches a
URL the server calls: the namespace of an in-cluster Service host, every address
for any other host. `defaultPort` is the port of a URL that names none; `http`
and `https` have their own.

```yaml
{{- $egress := list -}}
{{- with .Values.example.url -}}
{{- $egress = append $egress (include "helm-mcp-lib.networkPolicy.egressRule" (dict "ctx" $ "url" .) | fromJson) -}}
{{- end -}}
{{ include "helm-mcp-lib.networkPolicy" (dict "ctx" . "egress" $egress) }}
```

A host with one or two labels is read as a Service (`<service>` or
`<service>.<namespace>`), as the pod's resolver does. Write such a host outside the
cluster as an absolute name, with a trailing dot: `https://example.com.`.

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

The keys are part of helm-mcp-lib's `schemas/values.schema.json`, which a chart's
schema references at its root ([docs/schema.md](schema.md)).
