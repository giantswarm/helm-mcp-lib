package test

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const mcpOAuth = "github.com/giantswarm/mcp-oauth"

// TestIssuerSchemasMatchMCPOAuth keeps the closed issuer definitions of
// schemas/oauth.schema.json in step with the JSON keys mcp-oauth's
// oauthconfig reads for them, with certificateAuthority in place of caFile.
// The keys are unexported fields of oauthconfig, so they are read from the
// source of the mcp-oauth version this module requires.
func TestIssuerSchemasMatchMCPOAuth(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(library, "schemas", "oauth.schema.json"))
	require.NoError(t, err)
	var schema struct {
		Defs map[string]struct {
			Properties map[string]any `json:"properties"`
		} `json:"$defs"`
	}
	require.NoError(t, json.Unmarshal(raw, &schema))

	source := filepath.Join(mcpOAuthDir(t), "oauthconfig")
	for definition, structure := range map[string]struct {
		name string
		// deprecated are mcp-oauth keys the library does not offer.
		deprecated []string
	}{
		// authorizationServer.idPAuthorizationServers replaces the flag.
		"trustedIssuer":          {name: "trustedIssuer", deprecated: []string{"idPAuthorizationServer"}},
		"idPAuthorizationServer": {name: "idPAuthorizationServer"},
	} {
		t.Run(definition, func(t *testing.T) {
			var keys []string
			for _, key := range jsonKeys(t, source, structure.name) {
				switch {
				case slices.Contains(structure.deprecated, key):
				case key == "caFile":
					keys = append(keys, "certificateAuthority")
				default:
					keys = append(keys, key)
				}
			}
			properties := make([]string, 0, len(schema.Defs[definition].Properties))
			for property := range schema.Defs[definition].Properties {
				properties = append(properties, property)
			}
			require.ElementsMatch(t, keys, properties)
		})
	}
}

// mcpOAuthDir is the module cache directory of the required mcp-oauth. go
// test puts the go command that runs it first on PATH.
func mcpOAuthDir(t *testing.T) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "go", "list", "-m", "-f", "{{if .Replace}}{{.Replace.Dir}}{{else}}{{.Dir}}{{end}}", mcpOAuth).Output()
	require.NoError(t, err)
	dir := strings.TrimSpace(string(out))
	require.NotEmpty(t, dir, "%s is not downloaded", mcpOAuth)
	return dir
}

// jsonKeys returns the json tag names of the fields of the named struct type
// declared in the package at dir.
func jsonKeys(t *testing.T, dir, name string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	require.NoError(t, err)
	fileSet := token.NewFileSet()
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(fileSet, file, nil, parser.SkipObjectResolution)
		require.NoError(t, err)
		var keys []string
		found := false
		ast.Inspect(parsed, func(node ast.Node) bool {
			spec, ok := node.(*ast.TypeSpec)
			if !ok || spec.Name.Name != name {
				return !found
			}
			found = true
			for _, field := range spec.Type.(*ast.StructType).Fields.List {
				if field.Tag == nil {
					continue
				}
				tag := reflect.StructTag(strings.Trim(field.Tag.Value, "`")).Get("json")
				if key, _, _ := strings.Cut(tag, ","); key != "" && key != "-" {
					keys = append(keys, key)
				}
			}
			return false
		})
		if found {
			return keys
		}
	}
	require.FailNow(t, "struct not found", "%s in %s", name, dir)
	return nil
}
