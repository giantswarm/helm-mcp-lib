# OpenTelemetry environment

mcp-toolkit's `telemetry` module configures the OpenTelemetry SDK from the
standard `OTEL_*` variables. `helm-mcp-lib.observability.env` renders them from
`observability.otel` and `observability.metrics`. Call it with the root context in
the server container's `env`:

```yaml
          env:
            {{- include "helm-mcp-lib.oauth.env" . | nindent 12 }}
            {{- include "helm-mcp-lib.mcp.env" . | nindent 12 }}
            {{- include "helm-mcp-lib.observability.env" . | nindent 12 }}
```

## Traces

While `observability.otel.endpoint` is set, the template renders:

| Variable | From |
| --- | --- |
| `K8S_NAMESPACE_NAME`, `K8S_POD_NAME`, `K8S_NODE_NAME` | the downward API: `metadata.namespace`, `metadata.name`, `spec.nodeName` |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | `endpoint` |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | `protocol` |
| `OTEL_EXPORTER_OTLP_HEADERS` | `headers`, while set |
| `OTEL_TRACES_SAMPLER`, `OTEL_TRACES_SAMPLER_ARG` | `sampler`, `samplerArg`, each while set |
| `OTEL_RESOURCE_ATTRIBUTES` | `k8s.namespace.name`, `k8s.pod.name` and `k8s.node.name`, then `resourceAttributes` |

The downward-API variables come before `OTEL_RESOURCE_ATTRIBUTES`, because
Kubernetes expands `$(VAR)` only from variables defined earlier. With no endpoint
nothing is exported, and the W3C propagator still carries an inbound
`traceparent`.

| Value | Default |
| --- | --- |
| `observability.otel.endpoint` | `""`; an `http` or `https` URL |
| `observability.otel.protocol` | `grpc`; or `http/protobuf` |
| `observability.otel.headers` | `""` |
| `observability.otel.resourceAttributes` | `""` |
| `observability.otel.sampler` | `parentbased_traceidratio` |
| `observability.otel.samplerArg` | `"0.1"` |

`headers` and `resourceAttributes` are `key=value` pairs separated by commas, for
example `X-Scope-OrgID=giantswarm` for a multi-tenant collector. `headers` is
rendered as a plain value: it is for routing headers, not credentials. The
samplers are the ones the OpenTelemetry Go SDK reads from `OTEL_TRACES_SAMPLER`;
the parent-based ones follow the caller's sampling decision.

## Metrics

| Variable | While `observability.metrics.enabled` | Otherwise |
| --- | --- | --- |
| `OTEL_METRICS_EXPORTER` | `prometheus` | `none` |
| `OTEL_EXPORTER_PROMETHEUS_HOST` | `0.0.0.0` | not set |
| `OTEL_EXPORTER_PROMETHEUS_PORT` | `observability.metrics.port` | not set |

The Service and the ServiceMonitor scrape the same port
([docs/objects.md](objects.md)).

## Schema

[`otel.schema.json`](../helm/helm-mcp-lib/schemas/otel.schema.json) describes each
key:

```yaml
observability:
  metrics: {}  # @schema $ref: https://raw.githubusercontent.com/giantswarm/helm-mcp-lib/<version>/helm/helm-mcp-lib/schemas/metrics.schema.json; skipProperties: true
  otel: {}  # @schema $ref: https://raw.githubusercontent.com/giantswarm/helm-mcp-lib/<version>/helm/helm-mcp-lib/schemas/otel.schema.json; skipProperties: true
```
