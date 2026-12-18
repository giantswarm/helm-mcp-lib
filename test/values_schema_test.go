package test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

const githubOAuthSchema = "githubOAuth.schema.json"

func rootSchemaFragments(t *testing.T) []string {
	t.Helper()
	fragments, err := filepath.Glob(filepath.Join(library, "schemas", "*.schema.json"))
	require.NoError(t, err)
	var names []string
	for _, fragment := range fragments {
		switch name := filepath.Base(fragment); name {
		case "values.schema.json", githubOAuthSchema:
			// Consumers reference the GitHub OAuth schema explicitly at github.oauth.
		default:
			names = append(names, name)
		}
	}
	return names
}

// TestValuesSchemaReferencesEveryFragment keeps schemas/values.schema.json,
// the schema a chart references at its root, in step with its fragments.
func TestValuesSchemaReferencesEveryFragment(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(library, "schemas", "values.schema.json"))
	require.NoError(t, err)
	var schema map[string]any
	require.NoError(t, json.Unmarshal(raw, &schema))

	var refs []string
	var collect func(node any)
	collect = func(node any) {
		switch value := node.(type) {
		case map[string]any:
			if ref, ok := value["$ref"].(string); ok {
				refs = append(refs, ref)
			}
			for _, child := range value {
				collect(child)
			}
		case []any:
			for _, child := range value {
				collect(child)
			}
		}
	}
	collect(schema)

	names := rootSchemaFragments(t)
	slices.Sort(refs)
	slices.Sort(names)
	require.Equal(t, names, refs)
}

func TestChartCanOptInToGitHubOAuthSchema(t *testing.T) {
	helm := os.Getenv("HELM")
	if helm == "" {
		helm = "helm"
	}

	chartDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(chartDir, "Chart.yaml"),
		[]byte("apiVersion: v2\nname: github-oauth\nversion: 0.1.0\n"), 0o600))
	fragment, err := os.ReadFile(filepath.Join(library, "schemas", githubOAuthSchema))
	require.NoError(t, err)
	schema := `{"type":"object","properties":{"github":{"type":"object","properties":{"oauth":` +
		string(fragment) + `}}}}`
	require.NoError(t, os.WriteFile(filepath.Join(chartDir, "values.schema.json"), []byte(schema), 0o600))

	run(t, helm, "template", "r", chartDir, "--set",
		"github.oauth.client.id=fixture,github.oauth.tokenExchange.tokenEndpoint=https://muster.example.com/oauth/token")
	command := exec.CommandContext(t.Context(), helm, "template", "r", chartDir, "--set", "github.oauth.client.id=123")
	out, err := command.CombinedOutput()
	require.Error(t, err)
	require.Contains(t, string(out), "/github/oauth/client/id")
}

// TestChartSchemaTakesLibraryKeysAndRefusesOthers renders the example chart,
// whose values.schema.json references values.schema.json at its root and
// closes it with unevaluatedProperties: a key helm-mcp-lib reads is accepted
// although the chart's values.yaml does not name it, an unknown one is refused.
func TestChartSchemaTakesLibraryKeysAndRefusesOthers(t *testing.T) {
	helm := prepareExampleChart(t)
	base := []string{"template", "r", chart, "--set", "oauth.enabled=false"}

	run(t, helm, append(base, "--set", "replicaCount=2", "--set", "observability.otel.endpoint=http://otlp:4317")...)

	command := exec.CommandContext(t.Context(), helm, append(base, "--set", "replicas=2")...)
	out, err := command.CombinedOutput()
	require.Error(t, err)
	require.Contains(t, string(out), "/replicas")
}

func TestChartSchemaValidatesMCPPortAndNamespace(t *testing.T) {
	readSchema := func(path string) map[string]any {
		t.Helper()
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		var schema map[string]any
		require.NoError(t, json.Unmarshal(raw, &schema))
		return schema
	}
	bundle := readSchema(filepath.Join(chart, "values.schema.json"))
	for fragment, property := range map[string]string{
		"service.schema.json":         "mcpPort",
		"musterMCPServer.schema.json": "namespace",
	} {
		source := readSchema(filepath.Join(library, "schemas", fragment))
		require.Equal(t, objectField[map[string]any](t, source, "properties", property),
			objectField[map[string]any](t, bundle, "$defs", fragment, "properties", property), property)
	}

	helm := prepareExampleChart(t)
	base := []string{"template", "r", chart, "--set", "oauth.enabled=false"}
	run(t, helm, append(base, "--set", "service.mcpPort=8081,muster.mcpServer.namespace=other")...)

	for _, tc := range []struct {
		value string
		path  string
		want  string
	}{
		{value: `service.mcpPort="8081"`, path: "/service/mcpPort", want: "integer"},
		{value: "service.mcpPort=8081.5", path: "/service/mcpPort", want: "integer"},
		{value: "muster.mcpServer.namespace=123", path: "/muster/mcpServer/namespace", want: "string"},
	} {
		t.Run(tc.value, func(t *testing.T) {
			command := exec.CommandContext(t.Context(), helm, append(base, "--set-json", tc.value)...)
			out, err := command.CombinedOutput()
			require.Error(t, err)
			require.Contains(t, string(out), tc.path)
			require.Contains(t, string(out), tc.want)
		})
	}
}

func TestChartRejectsConflictingMCPPorts(t *testing.T) {
	helm := prepareExampleChart(t)
	base := []string{"template", "r", chart, "--set", "oauth.enabled=false"}
	for _, tc := range []struct {
		name        string
		args        []string
		conflicting string
	}{
		{name: "HTTP", args: []string{"--set", "service.mcpPort=8080"}, conflicting: "service.port"},
		{name: "metrics", args: []string{"--set", "service.mcpPort=9464"}, conflicting: "observability.metrics.port"},
		{
			name: "extra TCP port",
			args: []string{"--set", "service.mcpPort=8081",
				"--set-json", `service.extraPorts=[{"name":"other","port":8081}]`},
			conflicting: "service.extraPorts",
		},
		{
			name: "extra UDP port with the same number",
			args: []string{"--set", "service.mcpPort=8081",
				"--set-json", `service.extraPorts=[{"name":"other","port":8081,"protocol":"UDP"}]`},
			conflicting: "service.extraPorts",
		},
		{
			name: "extra port named mcp",
			args: []string{"--set", "service.mcpPort=8081",
				"--set-json", `service.extraPorts=[{"name":"mcp","port":8082}]`},
			conflicting: "service.extraPorts",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			command := exec.CommandContext(t.Context(), helm, append(base, tc.args...)...)
			out, err := command.CombinedOutput()
			require.Error(t, err)
			require.Contains(t, string(out), "service.mcpPort")
			require.Contains(t, string(out), tc.conflicting)
		})
	}

	t.Run("metrics disabled and distinct UDP port", func(t *testing.T) {
		out := run(t, helm, append(base, "--set", "service.mcpPort=9464,observability.metrics.enabled=false",
			"--set-json", `service.extraPorts=[{"name":"other","port":8082,"protocol":"UDP"}]`)...)
		service := decodeObjects(t, out)["Service"]
		ports := objectField[[]any](t, service, "spec", "ports")
		require.Contains(t, ports, map[string]any{"name": "other", "port": 8082, "protocol": "UDP"})
		require.Contains(t, ports, map[string]any{"name": "mcp", "port": 9464, "protocol": "TCP", "targetPort": "mcp"})
	})
}
