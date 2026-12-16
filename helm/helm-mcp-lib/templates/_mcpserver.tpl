{{/*
The server's muster MCPServer while muster.mcpServer.enabled: muster connects
to the Service at mcp.path over streamable HTTP, using service.mcpPort when
set and service.port otherwise. Other spec fields come from muster.mcpServer.
spec.auth renders while oauth.enabled: forwardToken unless an
authorizationServer or tokenExchange replaces it, and requiredAudiences
defaulting to the platform's global.identity.kubernetes.audiences.
Call with the root context or a dict holding ctx and optional labels and auth
maps that override the corresponding values.
*/}}
{{- define "helm-mcp-lib.musterMCPServer" -}}
{{- $root := . -}}
{{- $add := dict -}}
{{- if hasKey . "ctx" -}}
{{- $root = .ctx -}}
{{- $add = omit . "ctx" -}}
{{- end -}}
{{- $server := include "helm-mcp-lib.musterMCPServer.values" $root | fromJson -}}
{{- if $server.enabled -}}
{{- $service := include "helm-mcp-lib.service.values" $root | fromJson -}}
{{- $oauth := include "helm-mcp-lib.oauth.values" $root | fromJson -}}
{{- $name := $server.name | default (include "helm-mcp-lib.name" $root) -}}
{{- $labels := mergeOverwrite (include "helm-mcp-lib.labels" $root | fromYaml) (dict "muster.giantswarm.io/type" $name) $server.labels ($add.labels | default dict) -}}
{{- $mcp := include "helm-mcp-lib.mcp.values" $root | fromJson -}}
apiVersion: muster.giantswarm.io/v1alpha1
kind: MCPServer
metadata:
  name: {{ $name }}
  namespace: {{ if $server.namespace }}{{ $server.namespace | quote }}{{ else }}{{ $root.Release.Namespace }}{{ end }}
  labels:
    {{- toYaml $labels | nindent 4 }}
  {{- with $server.displayName }}
  annotations:
    ui.giantswarm.io/display-name: {{ . | quote }}
  {{- end }}
spec:
  type: streamable-http
  url: http://{{ include "helm-mcp-lib.fullname" $root }}.{{ $root.Release.Namespace }}.svc.cluster.local:{{ $service.mcpPort | default $service.port | int }}{{ $mcp.path }}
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
  {{- $computedAuth := $add.auth | default dict }}
  {{- include "helm-mcp-lib.musterMCPServer.overlayAuth" (dict "auth" $auth "computed" $computedAuth) }}
  {{- $requiredAudiences := $auth.requiredAudiences }}
  {{- if and (empty $requiredAudiences) (not (hasKey $computedAuth "requiredAudiences")) }}
    {{- $requiredAudiences = dig "identity" "kubernetes" "audiences" list ($root.Values.global | default dict) }}
  {{- end }}
  auth:
    type: {{ $auth.type }}
    {{- if not (or $auth.authorizationServer (dig "enabled" false ($auth.tokenExchange | default dict))) }}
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
Merge computed auth into the render's local values map. An explicit empty
map removes that field, including optional fields nested inside auth.
*/}}
{{- define "helm-mcp-lib.musterMCPServer.overlayAuth" -}}
{{- $auth := .auth -}}
{{- range $key, $value := .computed -}}
  {{- if not (kindIs "map" $value) -}}
    {{- $_ := set $auth $key $value -}}
  {{- else if empty $value -}}
    {{- $_ := unset $auth $key -}}
  {{- else -}}
    {{- $child := get $auth $key -}}
    {{- if not (kindIs "map" $child) -}}
      {{- $child = dict -}}
      {{- $_ := set $auth $key $child -}}
    {{- end -}}
    {{- include "helm-mcp-lib.musterMCPServer.overlayAuth" (dict "auth" $child "computed" $value) -}}
  {{- end -}}
{{- end -}}
{{- end -}}

{{/*
The defaults of .Values.muster.mcpServer. schemas/musterMCPServer.schema.json
documents the same values as its `default`s.
*/}}
{{- define "helm-mcp-lib.musterMCPServer.defaults" -}}
enabled: false
name: ""
namespace: ""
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
