package test

import (
	"os"
	"os/exec"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNetworkPolicyEgressRule(t *testing.T) {
	helm := prepareExampleChart(t)
	consumer := t.TempDir()
	require.NoError(t, os.CopyFS(consumer, os.DirFS(chart)))
	arguments := func(call string) []string {
		writeTemplate(t, consumer, "networkpolicy", `
{{- $rule := include "helm-mcp-lib.networkPolicy.egressRule" (dict "ctx" . `+call+`) | fromJson -}}
{{ include "helm-mcp-lib.networkPolicy" (dict "ctx" . "egress" (list $rule)) }}`)
		return []string{"template", "r", consumer, "--namespace", "release-ns",
			"--set", "oauth.enabled=false,networkPolicy.enabled=true", "--show-only", "templates/networkpolicy.yaml"}
	}

	for name, tc := range map[string]struct {
		url         string
		defaultPort int
		namespace   string
		port        int
	}{
		"Service in another namespace":       {url: "http://otlp.observability.svc.cluster.local:4318/v1", namespace: "observability", port: 4318},
		"Service named with its namespace":   {url: "http://otlp.observability", namespace: "observability", port: 80},
		"Service in the release's namespace": {url: "http://otlp:4318", namespace: "release-ns", port: 4318},
		"address without a scheme":           {url: "valkey.valkey.svc:6379", namespace: "valkey", port: 6379},
		"address without a scheme or a port": {url: "valkey.valkey.svc", defaultPort: 6379, namespace: "valkey", port: 6379},
		"defaultPort before the scheme's":    {url: "https://otlp.observability.svc", defaultPort: 4317, namespace: "observability", port: 4317},
		"host outside the cluster":           {url: "https://dex.example.com/dex", port: 443},
		"absolute name outside the cluster":  {url: "https://example.com.", port: 443},
		"IPv4 address":                       {url: "http://10.0.0.1:4318", port: 4318},
		"IPv6 address":                       {url: "http://[fd00::1]:4318", port: 4318},
		"IPv6 address at the scheme's port":  {url: "https://[fd00::1]", port: 443},
	} {
		t.Run(name, func(t *testing.T) {
			call := `"url" "` + tc.url + `"`
			if tc.defaultPort != 0 {
				call += ` "defaultPort" ` + strconv.Itoa(tc.defaultPort)
			}
			policy := decodeObjects(t, run(t, helm, arguments(call)...))["NetworkPolicy"]
			peer := map[string]any{"ipBlock": map[string]any{"cidr": "0.0.0.0/0"}}
			if tc.namespace != "" {
				peer = map[string]any{"namespaceSelector": map[string]any{
					"matchLabels": map[string]any{"kubernetes.io/metadata.name": tc.namespace},
				}}
			}
			require.Equal(t, map[string]any{
				"to":    []any{peer},
				"ports": []any{map[string]any{"port": tc.port, "protocol": "TCP"}},
			}, objectField[[]any](t, policy, "spec", "egress")[1])
		})
	}

	for name, call := range map[string]string{
		"no port": `"url" "valkey.valkey.svc"`,
		"no host": `"url" "http://"`,
	} {
		t.Run(name, func(t *testing.T) {
			out, err := exec.CommandContext(t.Context(), helm, arguments(call)...).CombinedOutput()
			require.Error(t, err)
			require.Contains(t, string(out), "needs a host and a port")
		})
	}
}

func TestNetworkPolicyListsARuleOnce(t *testing.T) {
	helm := prepareExampleChart(t)
	consumer := t.TempDir()
	require.NoError(t, os.CopyFS(consumer, os.DirFS(chart)))
	writeTemplate(t, consumer, "networkpolicy", `
{{- $rule := include "helm-mcp-lib.networkPolicy.egressRule" (dict "ctx" . "url" "https://dex.example.com") | fromJson -}}
{{ include "helm-mcp-lib.networkPolicy" (dict "ctx" . "egress" (list $rule)) }}`)
	out := run(t, helm, "template", "r", consumer, "--set", "oauth.enabled=false,networkPolicy.enabled=true",
		"--set-json", `networkPolicy.egress=[{"to":[{"ipBlock":{"cidr":"0.0.0.0/0"}}],"ports":[{"protocol":"TCP","port":443}]}]`,
		"--show-only", "templates/networkpolicy.yaml")
	egress := objectField[[]any](t, decodeObjects(t, out)["NetworkPolicy"], "spec", "egress")
	require.Len(t, egress, 2, "DNS and the one rule")
}
