package test

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOAuthEncryptionKeyWithNamespacedLookups(t *testing.T) {
	helm := prepareExampleChart(t)
	const generatedResourceName = "r-mcp-server-oauth-encryption-key"
	const secretEntry = "encryption-key"
	const checksumAnnotation = "checksum/oauth-encryption-key"
	keyFileContents := base64.StdEncoding.EncodeToString(make([]byte, 32))
	existingSecretData := base64.StdEncoding.EncodeToString([]byte(keyFileContents))
	var keySecretExists atomic.Bool

	cluster := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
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
		case "/api/v1/namespaces/fixtures/secrets/" + generatedResourceName:
			if !keySecretExists.Load() {
				w.WriteHeader(http.StatusNotFound)
				_, _ = fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`)
				return
			}
			_, _ = fmt.Fprintf(w, `{"kind":"Secret","apiVersion":"v1","metadata":{
				"name":%q,"namespace":"fixtures","labels":{"app.kubernetes.io/managed-by":"Helm"},
				"annotations":{"meta.helm.sh/release-name":"r","meta.helm.sh/release-namespace":"fixtures"}
			},"data":{"encryption-key":%q}}`, generatedResourceName, existingSecretData)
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
	const helmTemplateCommand = "template"
	args := []string{helmTemplateCommand, "r", chart, "--namespace=fixtures", "--kubeconfig", kubeconfig, "--kube-context=fixtures",
		"-f", filepath.Join(chart, "tests", "values", "resource-server.yaml"),
		"--set=ciliumNetworkPolicy.enabled=false", "--disable-openapi-validation"}
	render := func(flags ...string) map[string]map[string]any {
		t.Helper()
		return decodeObjects(t, run(t, helm, append(args, flags...)...))
	}
	assertKeyChecksum := func(objects map[string]map[string]any, secretData string) {
		t.Helper()
		checksum := objectField[string](t, objects["Deployment"], "spec", "template", "metadata", "annotations", checksumAnnotation)
		require.Equal(t, fmt.Sprintf("%x", sha256.Sum256([]byte(secretData))), checksum)
	}

	offline := render("--dry-run=client")
	require.NotContains(t, offline, "Secret", "an offline render generated a Secret")
	podMetadata := objectField[map[string]any](t, offline["Deployment"], "spec", "template", "metadata")
	annotations, _ := podMetadata["annotations"].(map[string]any)
	require.NotContains(t, annotations, checksumAnnotation)

	install := render("--dry-run=server")
	require.Equal(t, generatedResourceName, objectField[string](t, install["Secret"], "metadata", "name"))
	generatedSecretData := objectField[string](t, install["Secret"], "data", secretEntry)
	mountedKeyFile, err := base64.StdEncoding.DecodeString(generatedSecretData)
	require.NoError(t, err)
	keyBytes, err := base64.StdEncoding.DecodeString(string(mountedKeyFile))
	require.NoError(t, err)
	require.Len(t, keyBytes, 32)
	assertKeyChecksum(install, generatedSecretData)

	keySecretExists.Store(true)
	upgrade := render("--dry-run=server", "--is-upgrade")
	require.Equal(t, existingSecretData, objectField[string](t, upgrade["Secret"], "data", secretEntry))
	assertKeyChecksum(upgrade, existingSecretData)
}
