# Autoscaling and disruption budget

Each template takes the root context and renders one object, or nothing while it is
off:

```yaml
# templates/hpa.yaml
{{ include "helm-mcp-lib.hpa" . }}
# templates/pdb.yaml
{{ include "helm-mcp-lib.podDisruptionBudget" . }}
# templates/vpa.yaml
{{ include "helm-mcp-lib.verticalPodAutoscaler" . }}
```

More than one replica needs mcp-oauth's state in shared storage
(`oauth.authorizationServer.storage`, [docs/oauth.md](oauth.md)).

## HorizontalPodAutoscaler

`autoscaling/v2`, scaling the Deployment on the utilization of the server's
requests. While it is on, the Deployment sets no `replicas`.

| Value | Default |
| --- | --- |
| `autoscaling.enabled` | `false` |
| `autoscaling.minReplicas` | `2` |
| `autoscaling.maxReplicas` | `6`; the render refuses fewer than `minReplicas` |
| `autoscaling.targetCPUUtilizationPercentage` | `70`; `null` scales on none |
| `autoscaling.targetMemoryUtilizationPercentage` | `null` |
| `autoscaling.behavior` | `{}`, Kubernetes's |

## PodDisruptionBudget

`policy/v1`, rendered while enabled and the Deployment runs more than one replica
or autoscales, as loki does: a budget on a single replica would block every node
drain.

| Value | Default |
| --- | --- |
| `podDisruptionBudget.enabled` | `true` |
| `podDisruptionBudget.minAvailable` | `1` |
| `podDisruptionBudget.maxUnavailable` | `null`; replaces `minAvailable` while set |
| `podDisruptionBudget.unhealthyPodEvictionPolicy` | `AlwaysAllow`, so a drain removes a pod that is not ready |

## VerticalPodAutoscaler

`autoscaling.k8s.io/v1`; the cluster must serve its CRD. `updatePolicy`,
`resourcePolicy` and `recommenders` are the CRD's own fields, written as given and
checked against the CRD of VPA 1.5.1, the version the management clusters run.

| Value | Default |
| --- | --- |
| `verticalPodAutoscaler.enabled` | `false` |
| `verticalPodAutoscaler.updatePolicy` | `updateMode: Recreate` |
| `verticalPodAutoscaler.resourcePolicy` | one container policy for `*` with `controlledValues: RequestsOnly` |
| `verticalPodAutoscaler.recommenders` | `[]`, the default recommender |

The default moves requests only, so the memory limit stays as set. A chart's
`resourcePolicy` replaces the default whole: its `containerPolicies` are not merged
item by item.

The render refuses both autoscalers on the same resource, because they act on the
same signal and work against each other: while the HorizontalPodAutoscaler scales on
CPU or memory, the VerticalPodAutoscaler's policy for the server container (by its
name, else `*`) must leave that resource out of `controlledResources` or set `mode:
Off`, or its `updateMode` must be `Off`.

## Schemas

```yaml
autoscaling: {}  # @schema $ref: https://raw.githubusercontent.com/giantswarm/helm-mcp-lib/<version>/helm/helm-mcp-lib/schemas/autoscaling.schema.json; skipProperties: true
podDisruptionBudget: {}  # @schema $ref: https://raw.githubusercontent.com/giantswarm/helm-mcp-lib/<version>/helm/helm-mcp-lib/schemas/podDisruptionBudget.schema.json; skipProperties: true
verticalPodAutoscaler: {}  # @schema $ref: https://raw.githubusercontent.com/giantswarm/helm-mcp-lib/<version>/helm/helm-mcp-lib/schemas/verticalPodAutoscaler.schema.json; skipProperties: true
```
