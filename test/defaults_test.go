package test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

const library = "../helm/helm-mcp-lib"

// TestSchemaDefaultsMatchTheLibrary keeps the `default`s that
// schemas/oauth.schema.json documents equal to the values the library
// renders for a chart that sets no oauth block.
func TestSchemaDefaultsMatchTheLibrary(t *testing.T) {
	helm := os.Getenv("HELM")
	if helm == "" {
		helm = "helm"
	}
	lib, err := filepath.Abs(library)
	require.NoError(t, err)

	chart := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(chart, "Chart.yaml"), []byte(`apiVersion: v2
name: defaults
version: 0.1.0
dependencies:
  - name: helm-mcp-lib
    version: ">= 0.0.0-0"
    repository: file://`+lib+"\n"), 0o600))
	require.NoError(t, os.Mkdir(filepath.Join(chart, "templates"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(chart, "templates", "oauth.json"), []byte(`{{ include "helm-mcp-lib.oauth.values" . }}`), 0o600))
	run(t, helm, "dependency", "update", chart)

	// YAML decodes the rendered JSON behind helm's "# Source" header, and the
	// schema, into the same Go types.
	var rendered map[string]any
	require.NoError(t, yaml.Unmarshal(run(t, helm, "template", "r", chart, "--show-only", "templates/oauth.json"), &rendered))

	raw, err := os.ReadFile(filepath.Join(library, "schemas", "oauth.schema.json"))
	require.NoError(t, err)
	var schema map[string]any
	require.NoError(t, yaml.Unmarshal(raw, &schema))

	require.Equal(t, schemaDefaults(schema), rendered)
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
