# Names, labels, Service and ServiceAccount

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
| `serviceAccount.automountServiceAccountToken` | `false` |

`automountServiceAccountToken` is the ServiceAccount's own. A server that calls the
Kubernetes API sets `automountServiceAccountToken` in its pod spec, which takes
precedence.

[`schemas/serviceAccount.schema.json`](../helm/helm-mcp-lib/schemas/serviceAccount.schema.json)
describes each key:

```yaml
serviceAccount: {}  # @schema $ref: https://raw.githubusercontent.com/giantswarm/helm-mcp-lib/<version>/helm/helm-mcp-lib/schemas/serviceAccount.schema.json; skipProperties: true
```
