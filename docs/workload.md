# Deployment

`helm-mcp-lib.deployment` renders the server's whole Deployment from the chart's
values, as grafana-community's loki and tempo-distributed charts render their
components. Every part is also a template of its own, so a chart that needs its own
Deployment calls the parts one by one.

```yaml
# templates/deployment.yaml
{{ include "helm-mcp-lib.deployment" . }}
```

## What the chart adds

What a chart computes itself, from its own values, goes in a dict with the root
context as `ctx`. Each key is added after the library's entries of that kind and
before the values of the same kind:

| Key | Added to |
| --- | --- |
| `env`, `envFrom` | the server container's `env` and `envFrom` |
| `args` | the server container's `args`, after `args` and before `extraArgs` |
| `ports` | the server container's ports, after `http` and `metrics` |
| `volumeMounts`, `volumes` | the server container's mounts and the pod's volumes |
| `initContainers`, `containers` | the pod's init containers and containers |
| `podAnnotations`, `podLabels` | the pod's annotations and labels, e.g. a checksum of a ConfigMap |

```yaml
{{- $env := list -}}
{{- with .Values.upstream -}}
{{- $env = append $env (dict "name" "UPSTREAM_URL" "value" .) -}}
{{- end -}}
{{ include "helm-mcp-lib.deployment" (dict "ctx" . "env" $env "podAnnotations" (dict "checksum/upstream" (.Values.upstream | sha256sum))) }}
```

## Templates

Each takes the root context or the dict above.

| Template | Renders |
| --- | --- |
| `helm-mcp-lib.deployment` | the Deployment |
| `helm-mcp-lib.podTemplate` | its `spec.template` |
| `helm-mcp-lib.container` | the server container, named after the chart |
| `helm-mcp-lib.container.env` | the server container's `env` |
| `helm-mcp-lib.volumeMounts`, `helm-mcp-lib.volumes` | the server container's mounts and the pod's volumes |
| `helm-mcp-lib.image` | the image reference; root context only |

The server container's `env` is, in order: `POD_NAMESPACE`, `POD_NAME` and
`NODE_NAME` from the downward API; mcp-oauth's variables
([docs/oauth.md](oauth.md)); `MCP_ALLOWED_HOSTS` and `MCP_ALLOWED_ORIGINS`
([docs/pod.md](pod.md)); the OpenTelemetry variables
([docs/observability.md](observability.md)); the chart's own; then `extraEnv`. A
variable is rendered once, where it is first defined, and a name in `extraEnv`
replaces the earlier variable of that name, so an installation can override any of
them.

The root filesystem is read-only by default, so the library mounts an `emptyDir` at
`/tmp`, unless the chart or `volumeMounts` mounts something else there.

The container's `http` port is `service.port`, which the Service targets by name,
as in `helm create`.

## Values

Names follow `helm create`, then the Kubernetes field of the same name, then loki
and tempo-distributed.

| Value | Default |
| --- | --- |
| `replicaCount` | `1`; left out of the Deployment while `autoscaling.enabled` |
| `revisionHistoryLimit` | `3` |
| `strategy` | `{}`, Kubernetes's RollingUpdate |
| `image.registry` | `gsoci.azurecr.io`; empty leaves it out |
| `image.repository` | `""`, which is `giantswarm/<the chart's name>` |
| `image.tag` | `""`, which is the chart's `appVersion` |
| `image.digest` | `""`; `sha256:<64 hex digits>` pins the image after the tag |
| `image.pullPolicy` | `IfNotPresent` |
| `imagePullSecrets` | `[]` |
| `podAnnotations`, `podLabels` | `{}` |
| `resources` | requests `cpu: 50m`, `memory: 128Mi`, `ephemeral-storage: 64Mi`; limits `cpu: 500m`, `memory: 256Mi`, `ephemeral-storage: 256Mi` |
| `goSettings.goMemLimitFactor` | `0.85` |
| `goSettings.gogc` | `80` |
| `nodeSelector`, `affinity` | `{}` |
| `tolerations`, `topologySpreadConstraints` | `[]` |
| `priorityClassName` | `""` |
| `terminationGracePeriodSeconds` | `null`, Kubernetes's 30 |
| `lifecycle` | `{}` |
| `args`, `extraArgs` | `[]`; the chart sets `args`, an installation adds `extraArgs` |
| `extraEnv`, `extraEnvFrom` | `[]` |
| `volumes`, `volumeMounts` | `[]` |
| `initContainers`, `extraContainers` | `[]` |

A map value is merged over the library's default; any other value replaces it.

## Resources and the Go runtime

The default `resources` cover the managers' 7-day p99 usage on gazelle and graveler
(measured 2026-12-04: under 90 MiB of memory and 6 millicores of CPU) with room to
spare. A chart whose server needs more, such as muster, sets its own; `resources`
is merged over the default, so a chart sets only what differs. `/tmp` counts
against `ephemeral-storage`.

As tempo-distributed does, the library sets `GOMEMLIMIT` to
`goSettings.goMemLimitFactor` of the memory limit, so the garbage collector works
harder before the kernel kills the container, and `GOGC` to `goSettings.gogc`. `0`
leaves either out, and a variable of the same name in `extraEnv` replaces it.
`GOMAXPROCS` needs nothing: Go 1.25 and later read the container's CPU limit. A
VerticalPodAutoscaler moves requests only by default
([docs/autoscaling.md](autoscaling.md)), so the limit, and `GOMEMLIMIT`, stay as
set.

## Schemas

Each value has a fragment below [`schemas/`](../helm/helm-mcp-lib/schemas), a
Kubernetes schema the charts pin (v1.33.1) where there is one, with the library's
default. A map or list value is declared in `values.yaml`:

```yaml
image: {}  # @schema $ref: https://raw.githubusercontent.com/giantswarm/helm-mcp-lib/<version>/helm/helm-mcp-lib/schemas/image.schema.json; skipProperties: true
resources: {}  # @schema $ref: https://raw.githubusercontent.com/giantswarm/helm-mcp-lib/<version>/helm/helm-mcp-lib/schemas/resources.schema.json; skipProperties: true
```

A number declared in `values.yaml` would replace the library's default, so the
numbers are declared in the values file that only the schema generator reads, with
a placeholder of the right type:

```yaml
# schema.values.yaml
replicaCount: 1  # @schema $ref: https://raw.githubusercontent.com/giantswarm/helm-mcp-lib/<version>/helm/helm-mcp-lib/schemas/replicaCount.schema.json; skipProperties: true
revisionHistoryLimit: 3  # @schema $ref: https://raw.githubusercontent.com/giantswarm/helm-mcp-lib/<version>/helm/helm-mcp-lib/schemas/revisionHistoryLimit.schema.json; skipProperties: true
terminationGracePeriodSeconds: 30  # @schema $ref: https://raw.githubusercontent.com/giantswarm/helm-mcp-lib/<version>/helm/helm-mcp-lib/schemas/terminationGracePeriodSeconds.schema.json; skipProperties: true; type: [integer, "null"]
```
