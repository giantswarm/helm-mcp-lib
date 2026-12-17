package test

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGeneratedOAuthKeyWithNamespacedLookup(t *testing.T) {
	helm := os.Getenv("HELM")
	if helm == "" {
		helm = "helm"
	}
	run(t, helm, "dependency", "update", chart, "--skip-refresh")
	const secret = "r-mcp-server-oauth-encryption-key"
	encodedKey := base64.StdEncoding.EncodeToString(make([]byte, 32))
	fixtureKey := base64.StdEncoding.EncodeToString([]byte(encodedKey))
	var upgrading atomic.Bool

	cluster := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/version":
			_, _ = fmt.Fprint(w, `{"major":"1","minor":"37","gitVersion":"v1.37.0"}`)
		case "/api":
			_, _ = fmt.Fprint(w, `{"kind":"APIVersions","versions":["v1"]}`)
		case "/apis":
			_, _ = fmt.Fprint(w, `{"kind":"APIGroupList","apiVersion":"v1","groups":[{
				"name":"apps","versions":[{"groupVersion":"apps/v1","version":"v1"}],
				"preferredVersion":{"groupVersion":"apps/v1","version":"v1"}
			}]}`)
		case "/api/v1":
			_, _ = fmt.Fprint(w, `{"kind":"APIResourceList","groupVersion":"v1","resources":[
				{"name":"serviceaccounts","namespaced":true,"kind":"ServiceAccount","verbs":["list"]},
				{"name":"services","namespaced":true,"kind":"Service"},
				{"name":"secrets","namespaced":true,"kind":"Secret","verbs":["get"]},
				{"name":"namespaces","namespaced":false,"kind":"Namespace","verbs":["get"]}
			]}`)
		case "/apis/apps/v1":
			_, _ = fmt.Fprint(w, `{"kind":"APIResourceList","groupVersion":"apps/v1","resources":[
				{"name":"deployments","namespaced":true,"kind":"Deployment"}
			]}`)
		case "/api/v1/namespaces/fixtures/serviceaccounts":
			_, _ = fmt.Fprint(w, `{"kind":"ServiceAccountList","apiVersion":"v1","items":[]}`)
		case "/api/v1/namespaces/fixtures/serviceaccounts/r-mcp-server",
			"/api/v1/namespaces/fixtures/services/r-mcp-server",
			"/apis/apps/v1/namespaces/fixtures/deployments/r-mcp-server":
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`)
		case "/api/v1/namespaces/fixtures/secrets/" + secret:
			if !upgrading.Load() {
				w.WriteHeader(http.StatusNotFound)
				_, _ = fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`)
				return
			}
			_, _ = fmt.Fprintf(w, `{"kind":"Secret","apiVersion":"v1","metadata":{
				"name":%q,"namespace":"fixtures","labels":{"app.kubernetes.io/managed-by":"Helm"},
				"annotations":{"meta.helm.sh/release-name":"r","meta.helm.sh/release-namespace":"fixtures"}
			},"data":{"encryption-key":%q}}`, secret, fixtureKey)
		default:
			w.WriteHeader(http.StatusForbidden)
			_, _ = fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"Forbidden","code":403}`)
		}
	}))
	t.Cleanup(cluster.Close)

	kubeconfig := filepath.Join(t.TempDir(), "kubeconfig")
	require.NoError(t, os.WriteFile(kubeconfig, fmt.Appendf(nil, `apiVersion: v1
kind: Config
clusters:
- name: fixtures
  cluster: {server: %q}
contexts:
- name: fixtures
  context: {cluster: fixtures, user: installer}
current-context: fixtures
users:
- name: installer
  user: {}
`, cluster.URL), 0o600))
	args := []string{"template", "r", chart, "--namespace", "fixtures", "--kubeconfig", kubeconfig,
		"-f", filepath.Join(chart, "tests", "values", "resource-server.yaml"),
		"--set", "ciliumNetworkPolicy.enabled=false", "--disable-openapi-validation"}
	keyPattern := regexp.MustCompile(`(?m)^  encryption-key: "?([A-Za-z0-9+/=]+)"?$`)
	offline := run(t, helm, append(args, "--dry-run=client")...)
	require.False(t, keyPattern.Match(offline), "an offline render generated a key")
	require.NotContains(t, string(offline), "checksum/oauth-encryption-key:")

	install := run(t, helm, append(args, "--dry-run=server")...)
	match := keyPattern.FindSubmatch(install)
	require.Len(t, match, 2)
	mounted, err := base64.StdEncoding.DecodeString(string(match[1]))
	require.NoError(t, err)
	decoded, err := base64.StdEncoding.DecodeString(string(mounted))
	require.NoError(t, err)
	require.Equal(t, 32, len(decoded))
	require.True(t, bytes.Contains(install, fmt.Appendf(nil, "%x", sha256.Sum256(match[1]))),
		"the deployment checksum must match the generated key")

	upgrading.Store(true)
	upgrade := run(t, helm, append(args, "--dry-run=server", "--is-upgrade")...)
	match = keyPattern.FindSubmatch(upgrade)
	require.Len(t, match, 2)
	require.True(t, fixtureKey == string(match[1]), "an upgrade must reuse the existing key")
	require.True(t, bytes.Contains(upgrade, fmt.Appendf(nil, "%x", sha256.Sum256([]byte(fixtureKey)))),
		"the deployment checksum must match the existing key")
}
