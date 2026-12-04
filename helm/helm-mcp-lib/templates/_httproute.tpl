{{/*
The server's Gateway API HTTPRoute while httpRoute.enabled: each of
httpRoute.rules, its matches, filters and timeouts, sends requests to the Service's http
port. parentRefs default to the
platform's global.gatewayApi.parentRefs, and hostnames to <fullname>.<global.domain>,
the host the OAuth issuer defaults to. Call with the root context.
*/}}
{{- define "helm-mcp-lib.httpRoute" -}}
{{- $route := include "helm-mcp-lib.httpRoute.values" . | fromJson -}}
{{- if $route.enabled -}}
{{- $service := include "helm-mcp-lib.service.values" . | fromJson -}}
{{- $global := .Values.global | default dict -}}
{{- $parentRefs := $route.parentRefs | default (dig "gatewayApi" "parentRefs" list $global) -}}
{{- if not $parentRefs -}}
{{- fail "httpRoute.parentRefs (or global.gatewayApi.parentRefs) is required when httpRoute.enabled is true" -}}
{{- end -}}
{{- $hostnames := $route.hostnames -}}
{{- with dig "domain" "" $global -}}
{{- $hostnames = $hostnames | default (list (printf "%s.%s" (include "helm-mcp-lib.fullname" $) .)) -}}
{{- end -}}
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata:
  name: {{ include "helm-mcp-lib.fullname" . }}
  namespace: {{ .Release.Namespace }}
  labels:
    {{- include "helm-mcp-lib.labels" . | nindent 4 }}
    {{- with $route.labels }}
    {{- toYaml . | nindent 4 }}
    {{- end }}
  {{- with $route.annotations }}
  annotations:
    {{- toYaml . | nindent 4 }}
  {{- end }}
spec:
  parentRefs:
    {{- toYaml $parentRefs | nindent 4 }}
  {{- with $hostnames }}
  hostnames:
    {{- toYaml . | nindent 4 }}
  {{- end }}
  rules:
    {{- range $route.rules }}
    -
      {{- with .matches }}
      matches:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with .filters }}
      filters:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with .timeouts }}
      timeouts:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      backendRefs:
        - name: {{ include "helm-mcp-lib.fullname" $ }}
          port: {{ int $service.port }}
    {{- end }}
{{- end -}}
{{- end -}}

{{/*
The defaults of .Values.httpRoute. schemas/httpRoute.schema.json documents the
same values as its `default`s.
*/}}
{{- define "helm-mcp-lib.httpRoute.defaults" -}}
enabled: false
parentRefs: []
hostnames: []
rules:
  - matches:
      - path:
          type: PathPrefix
          value: /
annotations: {}
labels: {}
{{- end -}}

{{- define "helm-mcp-lib.httpRoute.values" -}}
{{- toJson (mergeOverwrite (include "helm-mcp-lib.httpRoute.defaults" . | fromYaml) (.Values.httpRoute | default dict)) -}}
{{- end -}}
