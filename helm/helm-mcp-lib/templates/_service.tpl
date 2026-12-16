{{/*
The server's Service: the http port, the mcp port while service.mcpPort is
set, the metrics port while observability.metrics.enabled, then
service.extraPorts. Call with the root context.
*/}}
{{- define "helm-mcp-lib.service" -}}
{{- $service := include "helm-mcp-lib.service.values" . | fromJson -}}
{{- $metrics := include "helm-mcp-lib.metrics.values" . | fromJson -}}
apiVersion: v1
kind: Service
metadata:
  name: {{ include "helm-mcp-lib.fullname" . }}
  namespace: {{ .Release.Namespace }}
  labels:
    {{- include "helm-mcp-lib.labels" . | nindent 4 }}
spec:
  type: {{ $service.type }}
  ports:
    - name: http
      port: {{ int $service.port }}
      targetPort: http
      protocol: TCP
    {{- with $service.mcpPort }}
    - name: mcp
      port: {{ int . }}
      targetPort: mcp
      protocol: TCP
    {{- end }}
    {{- if $metrics.enabled }}
    - name: metrics
      port: {{ int $metrics.port }}
      targetPort: metrics
      protocol: TCP
    {{- end }}
    {{- with $service.extraPorts }}
    {{- toYaml . | nindent 4 }}
    {{- end }}
  selector:
    {{- include "helm-mcp-lib.selectorLabels" . | nindent 4 }}
{{- end -}}

{{/*
The defaults of .Values.service. schemas/service.schema.json documents the same
values as its `default`s.
*/}}
{{- define "helm-mcp-lib.service.defaults" -}}
type: ClusterIP
port: 8080
extraPorts: []
{{- end -}}

{{- define "helm-mcp-lib.service.values" -}}
{{- toJson (mergeOverwrite (include "helm-mcp-lib.service.defaults" . | fromYaml) (.Values.service | default dict)) -}}
{{- end -}}

{{/*
The name of the container port serving MCP. Call with the root context.
*/}}
{{- define "helm-mcp-lib.mcp.portName" -}}
{{- if dig "mcpPort" 0 (.Values.service | default dict) -}}
mcp
{{- else -}}
http
{{- end -}}
{{- end -}}

{{/*
The defaults of .Values.observability.metrics. schemas/metrics.schema.json
documents the same values as its `default`s.
*/}}
{{- define "helm-mcp-lib.metrics.defaults" -}}
enabled: true
port: 9464
serviceMonitor:
  enabled: false
  interval: 60s
  labels:
    observability.giantswarm.io/tenant: giantswarm
{{- end -}}

{{- define "helm-mcp-lib.metrics.values" -}}
{{- toJson (mergeOverwrite (include "helm-mcp-lib.metrics.defaults" . | fromYaml) (dig "metrics" dict (.Values.observability | default dict))) -}}
{{- end -}}
