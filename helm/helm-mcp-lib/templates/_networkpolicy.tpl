{{/*
The server's networking.k8s.io/v1 NetworkPolicy while networkPolicy.enabled:
DNS egress to the cluster's resolvers, then networkPolicy.ingress and
networkPolicy.egress as written, each item a NetworkPolicyIngressRule or
NetworkPolicyEgressRule. Call with the root context or a dict holding ctx
and optional ingress and egress lists appended to the corresponding values,
without the rules the values already list.
*/}}
{{- define "helm-mcp-lib.networkPolicy" -}}
{{- $root := . -}}
{{- $add := dict -}}
{{- if hasKey . "ctx" -}}
{{- $root = .ctx -}}
{{- $add = omit . "ctx" -}}
{{- end -}}
{{- $policy := include "helm-mcp-lib.networkPolicy.values" $root | fromJson -}}
{{- if $policy.enabled -}}
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: {{ include "helm-mcp-lib.fullname" $root }}
  namespace: {{ $root.Release.Namespace }}
  labels:
    {{- include "helm-mcp-lib.labels" $root | nindent 4 }}
spec:
  podSelector:
    matchLabels:
      {{- include "helm-mcp-lib.selectorLabels" $root | nindent 6 }}
  policyTypes:
    - Ingress
    - Egress
  {{- with concat ($policy.ingress | default list) ($add.ingress | default list) | uniq }}
  ingress:
    {{- toYaml . | nindent 4 }}
  {{- else }}
  ingress: []
  {{- end }}
  egress:
    - to:
        - namespaceSelector:
            matchLabels:
              kubernetes.io/metadata.name: kube-system
          podSelector:
            matchExpressions:
              - key: k8s-app
                operator: In
                values:
                  - kube-dns
                  - coredns
                  - k8s-dns-node-cache
      ports:
        - port: 53
          protocol: UDP
        - port: 53
          protocol: TCP
        - port: 1053
          protocol: UDP
        - port: 1053
          protocol: TCP
    {{- with concat ($policy.egress | default list) ($add.egress | default list) | uniq }}
    {{- toYaml . | nindent 4 }}
    {{- end }}
{{- end -}}
{{- end -}}

{{/*
The defaults of .Values.networkPolicy. schemas/networkPolicy.schema.json
documents the same values as its `default`s.
*/}}
{{- define "helm-mcp-lib.networkPolicy.defaults" -}}
{{- $mcpPortName := include "helm-mcp-lib.mcp.portName" . -}}
enabled: false
ingress:
  - from:
      - podSelector:
          matchLabels:
            app.kubernetes.io/name: muster
      {{- if eq $mcpPortName "http" }}
      - podSelector:
          matchLabels:
            app.kubernetes.io/name: agentgateway
      {{- end }}
    ports:
      - port: {{ $mcpPortName }}
        protocol: TCP
  {{- with and (eq $mcpPortName "mcp") (include "helm-mcp-lib.httpRoute.backendPortNames" . | fromJsonArray) }}
  - from:
      - podSelector:
          matchLabels:
            app.kubernetes.io/name: agentgateway
    ports:
      {{- range . }}
      - port: {{ . }}
        protocol: TCP
      {{- end }}
  {{- end }}
  - from:
      - namespaceSelector:
          matchLabels:
            kubernetes.io/metadata.name: kube-system
        podSelector:
          matchLabels:
            app.kubernetes.io/name: alloy
            app.kubernetes.io/instance: alloy-metrics
    ports:
      - port: metrics
        protocol: TCP
egress: []
{{- end -}}

{{- define "helm-mcp-lib.networkPolicy.values" -}}
{{- toJson (mergeOverwrite (include "helm-mcp-lib.networkPolicy.defaults" . | fromYaml) (.Values.networkPolicy | default dict)) -}}
{{- end -}}

{{/*
The NetworkPolicyEgressRule, as JSON, that reaches the endpoint of a URL the
server calls, for the egress list of helm-mcp-lib.networkPolicy. Call with a
dict:

  ctx          the root context
  url          the endpoint, a URL or host[:port]
  defaultPort  the port of a url that names none; optional for http (80) and
               https (443)

The rule selects the namespace of a Service host, as the pod's resolver
completes the name: <service> (the release's namespace), <service>.<namespace>
or <service>.<namespace>.svc[...]. Any other host is every address, since a
NetworkPolicy matches no host names. A host outside the cluster with one or two
labels is written as an absolute name, with a trailing dot (example.com.).
*/}}
{{- define "helm-mcp-lib.networkPolicy.egressRule" -}}
{{- $url := urlParse (ternary .url (printf "//%s" .url) (contains "://" .url)) -}}
{{- $port := regexFind ":[0-9]+$" $url.host | trimPrefix ":" -}}
{{- $host := regexReplaceAll ":[0-9]+$" $url.host "" -}}
{{- if not $port -}}
{{- $port = .defaultPort | default (get (dict "http" 80 "https" 443) $url.scheme) -}}
{{- end -}}
{{- if or (not $host) (not $port) -}}
{{- fail (printf "helm-mcp-lib.networkPolicy.egressRule: %q needs a host and a port" .url) -}}
{{- end -}}
{{- $labels := splitList "." $host -}}
{{- $namespace := "" -}}
{{- if hasPrefix "[" $host -}}
{{- else if eq (len $labels) 1 -}}
{{- $namespace = .ctx.Release.Namespace -}}
{{- else if or (eq (len $labels) 2) (eq (index $labels 2) "svc") -}}
{{- $namespace = index $labels 1 -}}
{{- end -}}
{{- $peer := dict "ipBlock" (dict "cidr" "0.0.0.0/0") -}}
{{- if $namespace -}}
{{- $peer = dict "namespaceSelector" (dict "matchLabels" (dict "kubernetes.io/metadata.name" $namespace)) -}}
{{- end -}}
{{- toJson (dict "to" (list $peer) "ports" (list (dict "port" (int $port) "protocol" "TCP"))) -}}
{{- end -}}

{{/*
The server's cilium.io/v2 CiliumNetworkPolicy while
ciliumNetworkPolicy.enabled: the kubelet's probes from the host entity,
the local node, on the container port named http, DNS egress through Cilium's DNS proxy (which toFQDNs
egress rules need), then ciliumNetworkPolicy.ingress and
ciliumNetworkPolicy.egress as written, each item a CiliumNetworkPolicy rule.
Call with the root context or a dict holding ctx and optional ingress and
egress lists appended to the corresponding values.
*/}}
{{- define "helm-mcp-lib.ciliumNetworkPolicy" -}}
{{- $root := . -}}
{{- $add := dict -}}
{{- if hasKey . "ctx" -}}
{{- $root = .ctx -}}
{{- $add = omit . "ctx" -}}
{{- end -}}
{{- $policy := include "helm-mcp-lib.ciliumNetworkPolicy.values" $root | fromJson -}}
{{- if $policy.enabled -}}
apiVersion: cilium.io/v2
kind: CiliumNetworkPolicy
metadata:
  name: {{ include "helm-mcp-lib.fullname" $root }}
  namespace: {{ $root.Release.Namespace }}
  labels:
    {{- include "helm-mcp-lib.labels" $root | nindent 4 }}
spec:
  endpointSelector:
    matchLabels:
      {{- include "helm-mcp-lib.selectorLabels" $root | nindent 6 }}
  ingress:
    - fromEntities:
        - host
      toPorts:
        - ports:
            - port: http
              protocol: TCP
    {{- with concat ($policy.ingress | default list) ($add.ingress | default list) }}
    {{- toYaml . | nindent 4 }}
    {{- end }}
  egress:
    - toEndpoints:
        - matchLabels:
            io.kubernetes.pod.namespace: kube-system
            k8s-app: kube-dns
        - matchLabels:
            io.kubernetes.pod.namespace: kube-system
            k8s-app: coredns
        - matchLabels:
            io.kubernetes.pod.namespace: kube-system
            k8s-app: k8s-dns-node-cache
      toPorts:
        - ports:
            - port: "53"
              protocol: UDP
            - port: "53"
              protocol: TCP
            - port: "1053"
              protocol: UDP
            - port: "1053"
              protocol: TCP
          rules:
            dns:
              - matchPattern: "*"
    {{- with concat ($policy.egress | default list) ($add.egress | default list) }}
    {{- toYaml . | nindent 4 }}
    {{- end }}
{{- end -}}
{{- end -}}

{{/*
The defaults of .Values.ciliumNetworkPolicy.
schemas/ciliumNetworkPolicy.schema.json documents the same values as its
`default`s.
*/}}
{{- define "helm-mcp-lib.ciliumNetworkPolicy.defaults" -}}
{{- $mcpPortName := include "helm-mcp-lib.mcp.portName" . -}}
enabled: true
ingress:
  - fromEndpoints:
      - matchLabels:
          app.kubernetes.io/name: muster
      {{- if eq $mcpPortName "http" }}
      - matchLabels:
          app.kubernetes.io/name: agentgateway
      {{- end }}
    toPorts:
      - ports:
          - port: {{ $mcpPortName }}
            protocol: TCP
  {{- with and (eq $mcpPortName "mcp") (include "helm-mcp-lib.httpRoute.backendPortNames" . | fromJsonArray) }}
  - fromEndpoints:
      - matchLabels:
          app.kubernetes.io/name: agentgateway
    toPorts:
      - ports:
          {{- range . }}
          - port: {{ . }}
            protocol: TCP
          {{- end }}
  {{- end }}
  - fromEndpoints:
      - matchLabels:
          io.kubernetes.pod.namespace: kube-system
          app.kubernetes.io/name: alloy
          app.kubernetes.io/instance: alloy-metrics
    toPorts:
      - ports:
          - port: metrics
            protocol: TCP
egress: []
{{- end -}}

{{- define "helm-mcp-lib.ciliumNetworkPolicy.values" -}}
{{- toJson (mergeOverwrite (include "helm-mcp-lib.ciliumNetworkPolicy.defaults" . | fromYaml) (.Values.ciliumNetworkPolicy | default dict)) -}}
{{- end -}}
