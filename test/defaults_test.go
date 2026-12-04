package test

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

const library = "../helm/helm-mcp-lib"

// parts maps each schema fragment below schemas/ to the library template that
// renders its values merged over the library's defaults. A template written
// name:key is called with a dict of the root context and that key.
var parts = map[string]string{
	"ciliumNetworkPolicy.schema.json":           "helm-mcp-lib.ciliumNetworkPolicy.values",
	"livenessProbe.schema.json":                 "helm-mcp-lib.livenessProbe.values",
	"podSecurityContext.schema.json":            "helm-mcp-lib.podSecurityContext.values",
	"readinessProbe.schema.json":                "helm-mcp-lib.readinessProbe.values",
	"securityContext.schema.json":               "helm-mcp-lib.securityContext.values",
	"startupProbe.schema.json":                  "helm-mcp-lib.startupProbe.values",
	"httpRoute.schema.json":                     "helm-mcp-lib.httpRoute.values",
	"mcp.schema.json":                           "helm-mcp-lib.mcp.values",
	"metrics.schema.json":                       "helm-mcp-lib.metrics.values",
	"musterMCPServer.schema.json":               "helm-mcp-lib.musterMCPServer.values",
	"networkPolicy.schema.json":                 "helm-mcp-lib.networkPolicy.values",
	"oauth.schema.json":                         "helm-mcp-lib.oauth.values",
	"otel.schema.json":                          "helm-mcp-lib.otel.values",
	"service.schema.json":                       "helm-mcp-lib.service.values",
	"serviceAccount.schema.json":                "helm-mcp-lib.serviceAccount.values",
	"replicaCount.schema.json":                  "helm-mcp-lib.workload.value:replicaCount",
	"revisionHistoryLimit.schema.json":          "helm-mcp-lib.workload.value:revisionHistoryLimit",
	"strategy.schema.json":                      "helm-mcp-lib.workload.value:strategy",
	"image.schema.json":                         "helm-mcp-lib.workload.value:image",
	"imagePullSecrets.schema.json":              "helm-mcp-lib.workload.value:imagePullSecrets",
	"podAnnotations.schema.json":                "helm-mcp-lib.workload.value:podAnnotations",
	"podLabels.schema.json":                     "helm-mcp-lib.workload.value:podLabels",
	"resources.schema.json":                     "helm-mcp-lib.workload.value:resources",
	"nodeSelector.schema.json":                  "helm-mcp-lib.workload.value:nodeSelector",
	"tolerations.schema.json":                   "helm-mcp-lib.workload.value:tolerations",
	"autoscaling.schema.json":                   "helm-mcp-lib.autoscaling.values",
	"podDisruptionBudget.schema.json":           "helm-mcp-lib.podDisruptionBudget.values",
	"verticalPodAutoscaler.schema.json":         "helm-mcp-lib.verticalPodAutoscaler.values",
	"goSettings.schema.json":                    "helm-mcp-lib.workload.value:goSettings",
	"affinity.schema.json":                      "helm-mcp-lib.workload.value:affinity",
	"topologySpreadConstraints.schema.json":     "helm-mcp-lib.workload.value:topologySpreadConstraints",
	"priorityClassName.schema.json":             "helm-mcp-lib.workload.value:priorityClassName",
	"terminationGracePeriodSeconds.schema.json": "helm-mcp-lib.workload.value:terminationGracePeriodSeconds",
	"lifecycle.schema.json":                     "helm-mcp-lib.workload.value:lifecycle",
	"args.schema.json":                          "helm-mcp-lib.workload.value:args",
	"extraArgs.schema.json":                     "helm-mcp-lib.workload.value:extraArgs",
	"extraEnv.schema.json":                      "helm-mcp-lib.workload.value:extraEnv",
	"extraEnvFrom.schema.json":                  "helm-mcp-lib.workload.value:extraEnvFrom",
	"volumes.schema.json":                       "helm-mcp-lib.workload.value:volumes",
	"volumeMounts.schema.json":                  "helm-mcp-lib.workload.value:volumeMounts",
	"initContainers.schema.json":                "helm-mcp-lib.workload.value:initContainers",
	"extraContainers.schema.json":               "helm-mcp-lib.workload.value:extraContainers",
}

// TestSchemaDefaultsMatchTheLibrary keeps the `default`s each schema fragment
// documents equal to the values the library renders for a chart that sets
// none of them.
func TestSchemaDefaultsMatchTheLibrary(t *testing.T) {
	helm := os.Getenv("HELM")
	if helm == "" {
		helm = "helm"
	}
	lib, err := filepath.Abs(library)
	require.NoError(t, err)

	fragments, err := filepath.Glob(filepath.Join(library, "schemas", "*.schema.json"))
	require.NoError(t, err)
	names := make([]string, 0, len(fragments))
	for _, fragment := range fragments {
		if filepath.Base(fragment) == "values.schema.json" {
			continue
		}
		names = append(names, filepath.Base(fragment))
	}
	require.ElementsMatch(t, slices.Collect(maps.Keys(parts)), names, "every schema fragment needs its values template in parts")

	chart := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(chart, "Chart.yaml"), []byte(`apiVersion: v2
name: defaults
version: 0.1.0
dependencies:
  - name: helm-mcp-lib
    version: ">= 0.0.0-0"
    repository: file://`+lib+"\n"), 0o600))
	require.NoError(t, os.Mkdir(filepath.Join(chart, "templates"), 0o700))
	for fragment, template := range parts {
		call := `{{ include "` + template + `" . }}`
		if name, key, ok := strings.Cut(template, ":"); ok {
			// Helm reads every rendered file as a manifest, a mapping, so a
			// value that is a list or a scalar is wrapped in one.
			call = `value: {{ include "` + name + `" (dict "ctx" . "key" "` + key + `") }}`
		}
		require.NoError(t, os.WriteFile(filepath.Join(chart, "templates", fragment), []byte(call), 0o600))
	}
	run(t, helm, "dependency", "update", chart)

	for fragment := range parts {
		t.Run(fragment, func(t *testing.T) {
			// YAML decodes the rendered JSON behind helm's "# Source" header,
			// and the schema, into the same Go types.
			var rendered any
			out := run(t, helm, "template", "r", chart, "--show-only", "templates/"+fragment)
			if strings.Contains(parts[fragment], ":") {
				var wrapped struct {
					Value any `yaml:"value"`
				}
				require.NoError(t, yaml.Unmarshal(out, &wrapped))
				rendered = wrapped.Value
			} else {
				require.NoError(t, yaml.Unmarshal(out, &rendered))
			}

			raw, err := os.ReadFile(filepath.Join(library, "schemas", fragment))
			require.NoError(t, err)
			var schema map[string]any
			require.NoError(t, yaml.Unmarshal(raw, &schema))

			require.Equal(t, schemaDefaults(schema), rendered)
		})
	}
}

// schemaDefaults returns a node's `default`, or for an object without one
// the defaults of its properties.
func schemaDefaults(node map[string]any) any {
	if value, ok := node["default"]; ok {
		return value
	}
	properties, ok := node["properties"].(map[string]any)
	if !ok {
		return nil
	}
	defaults := map[string]any{}
	for name, property := range properties {
		if value := schemaDefaults(property.(map[string]any)); value != nil {
			defaults[name] = value
		}
	}
	return defaults
}
