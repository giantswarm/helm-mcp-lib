{{/*
The server's muster MCPServer while muster.mcpServer.enabled: muster connects
to the Service's http port at mcp.path over streamable HTTP. Every other spec
field of an HTTP server comes from muster.mcpServer as written; muster's CRD
validates them. spec.auth renders while oauth.enabled: forwardToken unless an
authorizationServer or tokenExchange replaces it, and requiredAudiences
defaulting to the platform's global.identity.kubernetes.audiences. Call with
the root context.
*/}}
{{- define "helm-mcp-lib.musterMCPServer" -}}
{{- $server := include "helm-mcp-lib.musterMCPServer.values" . | fromJson -}}
{{- if $server.enabled -}}
{{- $service := include "helm-mcp-lib.service.values" . | fromJson -}}
{{- $oauth := include "helm-mcp-lib.oauth.values" . | fromJson -}}
{{- $name := $server.name | default (include "helm-mcp-lib.name" .) -}}
{{- $labels := mergeOverwrite (include "helm-mcp-lib.labels" . | fromYaml) (dict "muster.giantswarm.io/type" $name) $server.labels -}}
{{- $mcp := include "helm-mcp-lib.mcp.values" . | fromJson -}}
apiVersion: muster.giantswarm.io/v1alpha1
kind: MCPServer
metadata:
  name: {{ $name }}
  namespace: {{ .Release.Namespace }}
  labels:
    {{- toYaml $labels | nindent 4 }}
  {{- with $server.displayName }}
  annotations:
    ui.giantswarm.io/display-name: {{ . | quote }}
  {{- end }}
spec:
  type: streamable-http
  url: http://{{ include "helm-mcp-lib.fullname" . }}.{{ .Release.Namespace }}.svc.cluster.local:{{ int $service.port }}{{ $mcp.path }}
  autoStart: {{ $server.autoStart }}
  {{- if $server.suspended }}
  suspended: true
  {{- end }}
  {{- with $server.timeout }}
  timeout: {{ int . }}
  {{- end }}
  {{- range $key := list "description" "toolPrefix" "approval" "family" "headers" "headersFrom" "requestMeta" "progress" }}
  {{- with index $server $key }}
  {{- if kindIs "string" . }}
  {{ $key }}: {{ . | quote }}
  {{- else }}
  {{ $key }}:
    {{- toYaml . | nindent 4 }}
  {{- end }}
  {{- end }}
  {{- end }}
  {{- if $oauth.enabled }}
  {{- $auth := $server.auth }}
  {{- $requiredAudiences := $auth.requiredAudiences | default (dig "identity" "kubernetes" "audiences" list (.Values.global | default dict)) }}
  auth:
    type: {{ $auth.type }}
    {{- if not (or $auth.authorizationServer (dig "enabled" false $auth.tokenExchange)) }}
    forwardToken: {{ $auth.forwardToken }}
    {{- end }}
    {{- if $auth.forwardIdentity }}
    forwardIdentity: true
    {{- end }}
    {{- with $requiredAudiences }}
    requiredAudiences:
      {{- toYaml . | nindent 6 }}
    {{- end }}
    {{- range $key := list "providerApps" "authorizationServer" "grantScope" "principalAudience" "tokenExchange" "sigv4" }}
    {{- with index $auth $key }}
    {{- if kindIs "string" . }}
    {{ $key }}: {{ . | quote }}
    {{- else }}
    {{ $key }}:
      {{- toYaml . | nindent 6 }}
    {{- end }}
    {{- end }}
    {{- end }}
  {{- end }}
{{- end -}}
{{- end -}}

{{/*
The defaults of .Values.muster.mcpServer. schemas/musterMCPServer.schema.json
documents the same values as its `default`s.
*/}}
{{- define "helm-mcp-lib.musterMCPServer.defaults" -}}
enabled: false
name: ""
displayName: ""
labels: {}
description: ""
autoStart: true
suspended: false
timeout: 0
toolPrefix: ""
approval: {}
family: {}
headers: {}
headersFrom: []
requestMeta: {}
progress: {}
auth:
  type: oauth
  forwardToken: true
  forwardIdentity: false
  requiredAudiences: []
  providerApps: []
  authorizationServer: {}
  grantScope: ""
  principalAudience: ""
  tokenExchange: {}
  sigv4: {}
{{- end -}}

{{- define "helm-mcp-lib.musterMCPServer.values" -}}
{{- toJson (mergeOverwrite (include "helm-mcp-lib.musterMCPServer.defaults" . | fromYaml) (dig "mcpServer" dict (.Values.muster | default dict))) -}}
{{- end -}}

{{/*
The defaults of .Values.mcp. schemas/mcp.schema.json documents the same values
as its `default`s.
*/}}
{{- define "helm-mcp-lib.mcp.defaults" -}}
path: /mcp
allowedHosts: []
allowedOrigins: []
{{- end -}}

{{- define "helm-mcp-lib.mcp.values" -}}
{{- toJson (mergeOverwrite (include "helm-mcp-lib.mcp.defaults" . | fromYaml) (.Values.mcp | default dict)) -}}
{{- end -}}

{{/*
Container env entries for mcp-toolkit's httpx.OriginPolicyFromEnv:
MCP_ALLOWED_HOSTS and MCP_ALLOWED_ORIGINS, comma-separated, from mcp.allowedHosts and
mcp.allowedOrigins, each only while set. Call with the root context:

  env:
    {{- include "helm-mcp-lib.mcp.env" . | nindent 12 }}
*/}}
{{- define "helm-mcp-lib.mcp.env" -}}
{{- $mcp := include "helm-mcp-lib.mcp.values" . | fromJson -}}
{{- $env := list -}}
{{- with $mcp.allowedHosts -}}
{{- $env = append $env (dict "name" "MCP_ALLOWED_HOSTS" "value" (join "," .)) -}}
{{- end -}}
{{- with $mcp.allowedOrigins -}}
{{- range . -}}
{{- if not (regexMatch "^https?://[^/?#]+$" .) -}}
{{- fail (printf "mcp.allowedOrigins: %q must be scheme://host[:port] with scheme http or https" .) -}}
{{- end -}}
{{- end -}}
{{- $env = append $env (dict "name" "MCP_ALLOWED_ORIGINS" "value" (join "," .)) -}}
{{- end -}}
{{- with $env -}}
{{- toYaml . -}}
{{- end -}}
{{- end -}}
