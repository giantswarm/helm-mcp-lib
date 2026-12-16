package test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v4"
)

func TestSharedMCPListenerPreservesRenderedObjects(t *testing.T) {
	helm := prepareExampleChart(t)
	want := sharedListenerObjects(t)
	got := renderListenerObjects(t, helm)
	require.Equal(t, want, got)
}

func TestDedicatedMCPListener(t *testing.T) {
	helm := prepareExampleChart(t)
	objects := renderListenerObjects(t, helm, "--set", "service.port=8090,service.mcpPort=8081")

	t.Run("named ports", func(t *testing.T) {
		pod := objectField[map[string]any](t, objects["Deployment"], "spec", "template", "spec")
		containers := objectField[[]any](t, pod, "containers")
		require.NotEmpty(t, containers)
		require.ElementsMatch(t, []any{
			map[string]any{"name": "http", "containerPort": 8090, "protocol": "TCP"},
			map[string]any{"name": "mcp", "containerPort": 8081, "protocol": "TCP"},
			map[string]any{"name": "metrics", "containerPort": 9464, "protocol": "TCP"},
		}, objectField[[]any](t, containers[0], "ports"))
		require.ElementsMatch(t, []any{
			map[string]any{"name": "http", "port": 8090, "targetPort": "http", "protocol": "TCP"},
			map[string]any{"name": "mcp", "port": 8081, "targetPort": "mcp", "protocol": "TCP"},
			map[string]any{"name": "metrics", "port": 9464, "targetPort": "metrics", "protocol": "TCP"},
		}, objectField[[]any](t, objects["Service"], "spec", "ports"))
	})
	t.Run("registration with both overrides", func(t *testing.T) {
		server := renderListenerObjects(t, helm, "--set", "service.mcpPort=8081,mcp.path=/tools,muster.mcpServer.namespace=other")["MCPServer"]
		require.Equal(t, "http://r-mcp-server.release-ns.svc.cluster.local:8081/tools",
			objectField[string](t, server, "spec", "url"))
		require.Equal(t, "other", objectField[string](t, server, "metadata", "namespace"))
	})
	t.Run("registration with dedicated port alone", func(t *testing.T) {
		server := objects["MCPServer"]
		require.Equal(t, "release-ns", objectField[string](t, server, "metadata", "namespace"))
		require.Equal(t, "http://r-mcp-server.release-ns.svc.cluster.local:8081/mcp", objectField[string](t, server, "spec", "url"))
	})
	t.Run("registration with namespace alone", func(t *testing.T) {
		server := renderListenerObjects(t, helm, "--set", "muster.mcpServer.namespace=other")["MCPServer"]
		require.Equal(t, "other", objectField[string](t, server, "metadata", "namespace"))
		require.Equal(t, "http://r-mcp-server.release-ns.svc.cluster.local:8080/mcp", objectField[string](t, server, "spec", "url"))
	})
	t.Run("caller ingress", func(t *testing.T) {
		baseline := sharedListenerObjects(t)
		networkIngress := objectField[[]any](t, baseline["NetworkPolicy"], "spec", "ingress")
		networkCallerRule := objectField[map[string]any](t, networkIngress[0])
		networkCallerRule["from"] = objectField[[]any](t, networkCallerRule, "from")[:1]
		networkPorts := objectField[[]any](t, networkIngress[0], "ports")
		networkPorts[0] = map[string]any{"port": "mcp", "protocol": "TCP"}
		ciliumIngress := objectField[[]any](t, baseline["CiliumNetworkPolicy"], "spec", "ingress")
		ciliumCallerRule := objectField[map[string]any](t, ciliumIngress[1])
		ciliumCallerRule["fromEndpoints"] = objectField[[]any](t, ciliumCallerRule, "fromEndpoints")[:1]
		ciliumToPorts := objectField[[]any](t, ciliumIngress[1], "toPorts")
		ciliumPorts := objectField[[]any](t, ciliumToPorts[0], "ports")
		ciliumPorts[0] = map[string]any{"port": "mcp", "protocol": "TCP"}

		for _, kind := range []string{"NetworkPolicy", "CiliumNetworkPolicy"} {
			require.Equal(t, baseline[kind], objects[kind], kind)
		}
	})
}

func TestMCPServerDictMergesComputedFields(t *testing.T) {
	helm := prepareExampleChart(t)
	consumer := t.TempDir()
	require.NoError(t, os.CopyFS(consumer, os.DirFS(chart)))
	base := []string{"template", "r", consumer, "--namespace", "release-ns",
		"-f", filepath.Join(chart, "tests", "values", "platform.yaml"),
		"--show-only", "templates/mcpserver.yaml",
		"--set", "muster.mcpServer.enabled=true"}

	t.Run("computed labels and forwarding", func(t *testing.T) {
		writeTemplate(t, consumer, "mcpserver", `
{{- $labels := dict "shared" "computed" "computed-only" "yes" -}}
{{- $auth := dict "providerApps" (list "computed-app") "requiredAudiences" (list "computed-audience") "forwardToken" true -}}
{{ include "helm-mcp-lib.musterMCPServer" (dict "ctx" . "labels" $labels "auth" $auth) }}`)
		out := run(t, helm, append(base,
			"--set", "muster.mcpServer.auth.forwardToken=false",
			"--set-json", `muster.mcpServer.labels={"shared":"values","values-only":"yes"}`,
			"--set-json", `muster.mcpServer.auth.providerApps=["values-app"]`,
			"--set-json", `muster.mcpServer.auth.requiredAudiences=["values-audience"]`)...)
		server := decodeObjects(t, out)["MCPServer"]
		labels := objectField[map[string]any](t, server, "metadata", "labels")
		require.Subset(t, labels, map[string]any{
			"shared": "computed", "computed-only": "yes", "values-only": "yes",
			"muster.giantswarm.io/type": "mcp-server",
		})
		require.Equal(t, map[string]any{
			"type": "oauth", "forwardToken": true,
			"providerApps": []any{"computed-app"}, "requiredAudiences": []any{"computed-audience"},
		}, objectField[map[string]any](t, server, "spec", "auth"))
	})
	t.Run("computed authorization server suppresses token forwarding", func(t *testing.T) {
		writeTemplate(t, consumer, "mcpserver", `
{{- $auth := dict "authorizationServer" (dict "issuer" "https://computed.example.com") "forwardIdentity" true -}}
{{ include "helm-mcp-lib.musterMCPServer" (dict "ctx" . "auth" $auth) }}`)
		for _, tc := range []struct {
			name      string
			args      []string
			audiences []any
		}{
			{name: "falls back to platform audiences", audiences: []any{"kubernetes", "mcp"}},
			{
				name:      "preserves audiences from values",
				args:      []string{"--set-json", `muster.mcpServer.auth.requiredAudiences=["values-audience"]`},
				audiences: []any{"values-audience"},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				server := decodeObjects(t, run(t, helm, append(base, tc.args...)...))["MCPServer"]
				auth := objectField[map[string]any](t, server, "spec", "auth")
				require.NotContains(t, auth, "forwardToken")
				require.Equal(t, true, auth["forwardIdentity"])
				require.Equal(t, map[string]any{"issuer": "https://computed.example.com"}, auth["authorizationServer"])
				require.Equal(t, tc.audiences, auth["requiredAudiences"])
			})
		}
	})
	t.Run("empty computed authorization server clears a values pin", func(t *testing.T) {
		writeTemplate(t, consumer, "mcpserver", `
{{- $auth := dict "authorizationServer" (dict) -}}
{{ include "helm-mcp-lib.musterMCPServer" (dict "ctx" . "auth" $auth) }}`)
		out := run(t, helm, append(base, "--set", "muster.mcpServer.auth.authorizationServer.issuer=https://values.example.com")...)
		server := decodeObjects(t, out)["MCPServer"]
		auth := objectField[map[string]any](t, server, "spec", "auth")
		require.NotContains(t, auth, "authorizationServer")
		require.Equal(t, true, auth["forwardToken"])
	})
	t.Run("empty nested credential reference clears while retaining sibling fields", func(t *testing.T) {
		writeTemplate(t, consumer, "mcpserver", `
{{- $auth := dict "authorizationServer" (dict "clientCredentialsSecretRef" (dict) "scopes" "read") -}}
{{ include "helm-mcp-lib.musterMCPServer" (dict "ctx" . "auth" $auth) }}`)
		out := run(t, helm, append(base, "--set-json",
			`muster.mcpServer.auth.authorizationServer={"issuer":"https://values.example.com","clientCredentialsSecretRef":{"name":"existing-client"},"scopes":"write"}`)...)
		server := decodeObjects(t, out)["MCPServer"]
		require.Equal(t, map[string]any{"issuer": "https://values.example.com", "scopes": "read"},
			objectField[map[string]any](t, server, "spec", "auth", "authorizationServer"))
	})
	t.Run("computed auth clears forwarding settings for another namespace", func(t *testing.T) {
		writeTemplate(t, consumer, "mcpserver", `
{{- $auth := dict "forwardToken" false "forwardIdentity" false "requiredAudiences" (list) "providerApps" (list) "tokenExchange" (dict) -}}
{{ include "helm-mcp-lib.musterMCPServer" (dict "ctx" . "auth" $auth) }}`)
		out := run(t, helm, append(base, "--set", "muster.mcpServer.namespace=other",
			"--set", "muster.mcpServer.auth.tokenExchange.enabled=true",
			"--set-json", `muster.mcpServer.auth.providerApps=["values-app"]`,
			"--set-json", `muster.mcpServer.auth.requiredAudiences=["values-audience"]`)...)
		server := decodeObjects(t, out)["MCPServer"]
		auth := objectField[map[string]any](t, server, "spec", "auth")
		require.NotContains(t, auth, "requiredAudiences")
		require.NotContains(t, auth, "providerApps")
		require.NotContains(t, auth, "tokenExchange")
		require.Equal(t, false, auth["forwardToken"])

		out = run(t, helm, append(base,
			"--set", "muster.mcpServer.namespace=other",
			"--set", "muster.mcpServer.auth.forwardIdentity=true",
			"--set", "muster.mcpServer.auth.authorizationServer.issuer=https://values.example.com")...)
		server = decodeObjects(t, out)["MCPServer"]
		auth = objectField[map[string]any](t, server, "spec", "auth")
		require.NotContains(t, auth, "forwardIdentity")
		require.Equal(t, map[string]any{"issuer": "https://values.example.com"}, auth["authorizationServer"])
	})
}

func TestDeploymentRejectsComputedMCPPortConflicts(t *testing.T) {
	helm := prepareExampleChart(t)
	consumer := t.TempDir()
	require.NoError(t, os.CopyFS(consumer, os.DirFS(chart)))
	base := []string{"template", "r", consumer, "--set", "oauth.enabled=false", "--show-only", "templates/deployment.yaml"}

	for _, tc := range []struct {
		name string
		port string
		want string
	}{
		{name: "duplicate name", port: `{"name":"mcp","containerPort":8082}`, want: "service.mcpPort reserves the container port name mcp"},
		{name: "duplicate TCP number", port: `{"name":"legacy-mcp","containerPort":8081,"protocol":"TCP"}`, want: "service.mcpPort 8081 conflicts with the container port at ports[0]"},
		{name: "omitted protocol", port: `{"name":"legacy-mcp","containerPort":8081}`, want: "service.mcpPort 8081 conflicts with the container port at ports[0]"},
		{name: "same number with UDP", port: `{"name":"other","containerPort":8081,"protocol":"UDP"}`, want: "service.mcpPort 8081 conflicts with the container port at ports[0]"},
		{name: "distinct TCP number", port: `{"name":"other","containerPort":8082,"protocol":"TCP"}`},
		{name: "distinct UDP number", port: `{"name":"other","containerPort":8082,"protocol":"UDP"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeTemplate(t, consumer, "deployment", `
{{- $port := fromJson `+"`"+tc.port+"`"+` -}}
{{ include "helm-mcp-lib.deployment" (dict "ctx" . "ports" (list $port)) }}`)
			run(t, helm, base...)

			args := append(base, "--set", "service.mcpPort=8081")
			if tc.want == "" {
				deployment := decodeObjects(t, run(t, helm, args...))["Deployment"]
				containers := objectField[[]any](t, deployment, "spec", "template", "spec", "containers")
				require.NotEmpty(t, containers)
				ports := objectField[[]any](t, containers[0], "ports")
				var computed map[string]any
				require.NoError(t, yaml.Unmarshal([]byte(tc.port), &computed))
				require.Contains(t, ports, computed)
				require.Contains(t, ports, map[string]any{"name": "mcp", "containerPort": 8081, "protocol": "TCP"})
				return
			}
			command := exec.CommandContext(t.Context(), helm, args...)
			out, err := command.CombinedOutput()
			require.Error(t, err)
			require.Contains(t, string(out), tc.want)
		})
	}
}

func TestDeploymentReservesDedicatedMCPPort(t *testing.T) {
	helm := prepareExampleChart(t)
	consumer := t.TempDir()
	require.NoError(t, os.CopyFS(consumer, os.DirFS(chart)))
	writeTemplate(t, consumer, "service", "")
	for _, tc := range []struct {
		name      string
		args      []string
		template  string
		want      string
		container string
		protocol  string
	}{
		{name: "HTTP port", args: []string{"--set", "service.mcpPort=8080"}, want: "conflicts with service.port"},
		{name: "metrics port", args: []string{"--set", "service.mcpPort=9464"}, want: "conflicts with observability.metrics.port"},
		{
			name: "sidecar port name",
			args: []string{"--set", "service.mcpPort=8081",
				"--set-json", `extraContainers=[{"name":"sidecar","image":"example.invalid/sidecar","ports":[{"name":"mcp","containerPort":9090}]}]`},
			want: `container "sidecar"`,
		},
		{
			name: "init container port name",
			args: []string{"--set", "service.mcpPort=8081",
				"--set-json", `initContainers=[{"name":"init","image":"example.invalid/init","ports":[{"name":"mcp","containerPort":9090}]}]`},
			want: `container "init"`,
		},
		{
			name: "sidecar TCP port number",
			args: []string{"--set", "service.mcpPort=8081",
				"--set-json", `extraContainers=[{"name":"sidecar","image":"example.invalid/sidecar","ports":[{"name":"other","containerPort":8081,"protocol":"TCP"}]}]`},
			want: `8081 conflicts with the TCP port in container "sidecar"`,
		},
		{
			name: "restartable init container defaults to TCP",
			args: []string{"--set", "service.mcpPort=8081",
				"--set-json", `initContainers=[{"name":"init","image":"example.invalid/init","restartPolicy":"Always","ports":[{"name":"other","containerPort":8081}]}]`},
			want: `8081 conflicts with the TCP port in container "init"`,
		},
		{
			name: "regular init container TCP on the same number",
			args: []string{"--set", "service.mcpPort=8081",
				"--set-json", `initContainers=[{"name":"init","image":"example.invalid/init","ports":[{"name":"other","containerPort":8081,"protocol":"TCP"}]}]`},
			container: "initContainers",
			protocol:  "TCP",
		},
		{
			name: "sidecar UDP on the same number",
			args: []string{"--set", "service.mcpPort=8081",
				"--set-json", `extraContainers=[{"name":"sidecar","image":"example.invalid/sidecar","ports":[{"name":"other","containerPort":8081,"protocol":"UDP"}]}]`},
			container: "containers",
			protocol:  "UDP",
		},
		{
			name: "computed sidecar port name",
			args: []string{"--set", "service.mcpPort=8081"},
			template: `
{{- $sidecar := dict "name" "computed-sidecar" "image" "example.invalid/sidecar" "ports" (list (dict "name" "mcp" "containerPort" 9090)) -}}
{{ include "helm-mcp-lib.deployment" (dict "ctx" . "containers" (list $sidecar)) }}`,
			want: `container "computed-sidecar"`,
		},
		{
			name: "computed init container port name",
			args: []string{"--set", "service.mcpPort=8081"},
			template: `
{{- $init := dict "name" "computed-init" "image" "example.invalid/init" "ports" (list (dict "name" "mcp" "containerPort" 9090)) -}}
{{ include "helm-mcp-lib.deployment" (dict "ctx" . "initContainers" (list $init)) }}`,
			want: `container "computed-init"`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.template != "" {
				writeTemplate(t, consumer, "deployment", tc.template)
			}
			base := []string{"template", "r", consumer, "--set", "oauth.enabled=false", "--show-only", "templates/deployment.yaml"}
			args := append(base, tc.args...)
			if tc.want == "" {
				deployment := decodeObjects(t, run(t, helm, args...))["Deployment"]
				pod := objectField[map[string]any](t, deployment, "spec", "template", "spec")
				containers := objectField[[]any](t, pod, tc.container)
				require.NotEmpty(t, containers)
				require.Contains(t, objectField[[]any](t, containers[len(containers)-1], "ports"),
					map[string]any{"name": "other", "containerPort": 8081, "protocol": tc.protocol})
				serverContainers := objectField[[]any](t, pod, "containers")
				require.NotEmpty(t, serverContainers)
				require.Contains(t, objectField[[]any](t, serverContainers[0], "ports"),
					map[string]any{"name": "mcp", "containerPort": 8081, "protocol": "TCP"})
				return
			}
			command := exec.CommandContext(t.Context(), helm, args...)
			out, err := command.CombinedOutput()
			require.Error(t, err)
			require.Contains(t, string(out), "service.mcpPort")
			require.Contains(t, string(out), tc.want)
		})
	}
}

func TestPolicyDictAppendsComputedRules(t *testing.T) {
	helm := prepareExampleChart(t)
	consumer := t.TempDir()
	require.NoError(t, os.CopyFS(consumer, os.DirFS(chart)))
	writeTemplate(t, consumer, "networkpolicy", `
{{- $peer := dict "namespaceSelector" (dict "matchLabels" (dict "kubernetes.io/metadata.name" "other")) -}}
{{- $ingress := dict "from" (list $peer) "ports" (list (dict "port" "mcp" "protocol" "TCP")) -}}
{{- $egress := dict "to" (list $peer) -}}
{{ include "helm-mcp-lib.networkPolicy" (dict "ctx" . "ingress" (list $ingress) "egress" (list $egress)) }}`)
	writeTemplate(t, consumer, "ciliumnetworkpolicy", `
{{- $peer := dict "matchLabels" (dict "io.kubernetes.pod.namespace" "other") -}}
{{- $ingress := dict "fromEndpoints" (list $peer) "toPorts" (list (dict "ports" (list (dict "port" "mcp" "protocol" "TCP")))) -}}
{{- $egress := dict "toEndpoints" (list $peer) -}}
{{ include "helm-mcp-lib.ciliumNetworkPolicy" (dict "ctx" . "ingress" (list $ingress) "egress" (list $egress)) }}`)

	defaultPolicies := renderListenerObjects(t, helm, "--set", "service.mcpPort=8081")
	for _, tc := range []struct {
		name        string
		ingressArgs []string
	}{
		{name: "with default ingress"},
		{name: "with values rules", ingressArgs: []string{
			"--set-json", `networkPolicy.ingress=[{"ports":[{"port":"http"}]}]`,
			"--set-json", `ciliumNetworkPolicy.ingress=[{"toPorts":[{"ports":[{"port":"http"}]}]}]`,
		}},
		{name: "with empty values ingress", ingressArgs: []string{
			"--set-json", "networkPolicy.ingress=[]",
			"--set-json", "ciliumNetworkPolicy.ingress=[]",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"--namespace", "release-ns",
				"--set", "oauth.enabled=false,networkPolicy.enabled=true,service.mcpPort=8081",
				"--show-only", "templates/networkpolicy.yaml", "--show-only", "templates/ciliumnetworkpolicy.yaml"}
			if tc.name != "with default ingress" {
				args = append(args,
					"--set-json", `networkPolicy.egress=[{"ports":[{"port":443}]}]`,
					"--set-json", `ciliumNetworkPolicy.egress=[{"toEntities":["kube-apiserver"]}]`)
			}
			args = append(args, tc.ingressArgs...)
			out := run(t, helm, append([]string{"template", "r", consumer}, args...)...)
			got := decodeObjects(t, out)

			peer := map[string]any{"namespaceSelector": map[string]any{
				"matchLabels": map[string]any{"kubernetes.io/metadata.name": "other"},
			}}
			ciliumPeer := map[string]any{"matchLabels": map[string]any{"io.kubernetes.pod.namespace": "other"}}
			mcpPorts := []any{map[string]any{"port": "mcp", "protocol": "TCP"}}
			httpPorts := []any{map[string]any{"port": "http"}}
			baseline := sharedListenerObjects(t)
			networkIngress := []any{}
			ciliumIngress := objectField[[]any](t, baseline["CiliumNetworkPolicy"], "spec", "ingress")[:1]
			switch tc.name {
			case "with default ingress":
				networkIngress = objectField[[]any](t, defaultPolicies["NetworkPolicy"], "spec", "ingress")
				ciliumIngress = objectField[[]any](t, defaultPolicies["CiliumNetworkPolicy"], "spec", "ingress")
			case "with values rules":
				networkIngress = append(networkIngress, map[string]any{"ports": httpPorts})
				ciliumIngress = append(ciliumIngress, map[string]any{"toPorts": []any{map[string]any{"ports": httpPorts}}})
			}
			require.Equal(t, append(networkIngress, map[string]any{"from": []any{peer}, "ports": mcpPorts}),
				objectField[[]any](t, got["NetworkPolicy"], "spec", "ingress"))
			require.Equal(t, append(ciliumIngress, map[string]any{
				"fromEndpoints": []any{ciliumPeer}, "toPorts": []any{map[string]any{"ports": mcpPorts}},
			}), objectField[[]any](t, got["CiliumNetworkPolicy"], "spec", "ingress"))
			networkEgress := objectField[[]any](t, baseline["NetworkPolicy"], "spec", "egress")
			ciliumEgress := objectField[[]any](t, baseline["CiliumNetworkPolicy"], "spec", "egress")
			if tc.name != "with default ingress" {
				networkEgress = append(networkEgress, map[string]any{"ports": []any{map[string]any{"port": 443}}})
				ciliumEgress = append(ciliumEgress, map[string]any{"toEntities": []any{"kube-apiserver"}})
			}
			require.Equal(t, append(networkEgress, map[string]any{"to": []any{peer}}),
				objectField[[]any](t, got["NetworkPolicy"], "spec", "egress"))
			require.Equal(t, append(ciliumEgress, map[string]any{"toEndpoints": []any{ciliumPeer}}),
				objectField[[]any](t, got["CiliumNetworkPolicy"], "spec", "egress"))
		})
	}
}

func prepareExampleChart(t *testing.T) string {
	t.Helper()
	helm := os.Getenv("HELM")
	if helm == "" {
		helm = "helm"
	}
	run(t, helm, "dependency", "update", chart, "--skip-refresh")
	return helm
}

func writeTemplate(t *testing.T, dir, name, template string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "templates", name+".yaml"), []byte(template), 0o600))
}

func renderListenerObjects(t *testing.T, helm string, overrides ...string) map[string]map[string]any {
	t.Helper()
	args := []string{"template", "r", chart, "--namespace", "release-ns",
		"--set", "oauth.enabled=false,muster.mcpServer.enabled=true,networkPolicy.enabled=true"}
	for _, name := range []string{"service", "deployment", "mcpserver", "networkpolicy", "ciliumnetworkpolicy"} {
		args = append(args, "--show-only", "templates/"+name+".yaml")
	}
	return decodeObjects(t, run(t, helm, append(args, overrides...)...))
}

// sharedListenerObjects records the five example objects rendered before the
// library gained a dedicated MCP port.
func sharedListenerObjects(t *testing.T) map[string]map[string]any {
	t.Helper()
	data, err := os.ReadFile("testdata/shared-listener.yaml")
	require.NoError(t, err)
	return decodeObjects(t, data)
}

func decodeObjects(t *testing.T, data []byte) map[string]map[string]any {
	t.Helper()
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	objects := map[string]map[string]any{}
	for {
		var object map[string]any
		err := decoder.Decode(&object)
		if errors.Is(err, io.EOF) {
			return objects
		}
		require.NoError(t, err)
		kind := objectField[string](t, object, "kind")
		require.NotContains(t, objects, kind, "duplicate object kind")
		objects[kind] = object
	}
}

func objectField[T any](t *testing.T, object any, path ...string) T {
	t.Helper()
	for _, name := range path {
		fields, ok := object.(map[string]any)
		require.True(t, ok, "expected mapping before %q in %v, got %T", name, path, object)
		object = fields[name]
	}
	value, ok := object.(T)
	require.True(t, ok, "field %v has unexpected value %v (%T)", path, object, object)
	return value
}
