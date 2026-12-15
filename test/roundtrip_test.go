package test

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"maps"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/giantswarm/mcp-oauth/oauthconfig"
	"github.com/giantswarm/mcp-oauth/providers/mock"
	"github.com/giantswarm/mcp-oauth/server"
	"github.com/giantswarm/mcp-oauth/storage/memory"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v4"
)

const chart = "../examples/mcp-server"

// objects are the Secrets and ConfigMaps the scenarios name, by kind/name and
// key, standing in for the cluster the kubelet reads them from.
type objects map[string]map[string]string

type keyItems struct {
	Name  string `yaml:"name"`
	Items []struct {
		Key  string `yaml:"key"`
		Path string `yaml:"path"`
	} `yaml:"items"`
}

type podSpec struct {
	Containers []struct {
		Env []struct {
			Name      string `yaml:"name"`
			Value     string `yaml:"value"`
			ValueFrom struct {
				FieldRef struct {
					FieldPath string `yaml:"fieldPath"`
				} `yaml:"fieldRef"`
			} `yaml:"valueFrom"`
		} `yaml:"env"`
		VolumeMounts []struct {
			Name      string `yaml:"name"`
			MountPath string `yaml:"mountPath"`
		} `yaml:"volumeMounts"`
	} `yaml:"containers"`
	Volumes []struct {
		Name      string `yaml:"name"`
		Projected struct {
			Sources []struct {
				Secret    *keyItems `yaml:"secret"`
				ConfigMap *keyItems `yaml:"configMap"`
			} `yaml:"sources"`
		} `yaml:"projected"`
	} `yaml:"volumes"`
	// fields are the downward-API values the kubelet would give the pod.
	fields map[string]string
}

func TestSettingsFromEnvLoadsTheRenderedChart(t *testing.T) {
	helm := os.Getenv("HELM")
	if helm == "" {
		helm = "helm"
	}
	run(t, helm, "dependency", "update", chart, "--skip-refresh")

	ca := certificateAuthority(t)
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	encryptionKey := base64.StdEncoding.EncodeToString(key)
	cluster := objects{
		"secret/idp":          {"dex-client-secret": "platform-secret"},
		"secret/idp-ca":       {"ca.crt": ca},
		"secret/dex-client":   {"secret": "dex-secret"},
		"secret/dex-ca":       {"bundle.pem": ca},
		"secret/registration": {"token": "initial-access-token"},
		"secret/valkey":       {"password": "valkey-password"},
		"secret/storage-key":  {"key": encryptionKey},
		// The Secret the chart generates; an offline render leaves it out.
		"secret/r-mcp-server-oauth-encryption-key": {"encryption-key": encryptionKey},
		"secret/google":       {"client-secret": "google-secret"},
		"secret/issuer-ca":    {"ca.crt": ca},
		"configmap/issuer-ca": {"ca.crt": ca},
	}

	t.Run("platform defaults", func(t *testing.T) {
		setEnv(t, render(t, helm, "platform.yaml"), cluster)
		settings, err := oauthconfig.SettingsFromEnv()
		require.NoError(t, err)

		require.Equal(t, "https://r-mcp-server.example.com", settings.Server.Issuer)
		require.NotNil(t, settings.Dex)
		require.Equal(t, "https://dex.example.com", settings.Dex.IssuerURL)
		require.Equal(t, "mcp", settings.Dex.ClientID)
		require.Equal(t, "platform-secret", settings.Dex.ClientSecret)
		require.NotNil(t, settings.Dex.RootCAs)
		require.Empty(t, settings.TrustedIssuers, "no issuer is trusted that trustedIssuers does not list")
		require.True(t, settings.Server.EnableClientIDMetadataDocuments)
		require.Nil(t, settings.Valkey)
		require.NotNil(t, settings.Encryptor)
	})

	t.Run("an OpenID Provider listed explicitly as a trusted issuer", func(t *testing.T) {
		setEnv(t, render(t, helm, "platform.yaml", "-f", filepath.Join(chart, "tests", "values", "bridge.yaml")), cluster)
		settings, err := oauthconfig.SettingsFromEnv()
		require.NoError(t, err)

		require.Len(t, settings.TrustedIssuers, 1)
		require.Equal(t, "https://dex.example.com", settings.TrustedIssuers[0].Issuer)
		require.Equal(t, []string{"muster"}, settings.TrustedIssuers[0].AllowedAudiences)
		require.True(t, settings.TrustedIssuers[0].OpenIDProvider)
		require.NotNil(t, settings.TrustedIssuers[0].RootCAs)
		require.False(t, settings.Server.RequireResourceAccessTokens)
	})

	t.Run("every authorization server setting", func(t *testing.T) {
		setEnv(t, render(t, helm, "full.yaml"), cluster)
		settings, err := oauthconfig.SettingsFromEnv()
		require.NoError(t, err)

		server := settings.Server
		require.Equal(t, "https://mcp.example.com", server.Issuer)
		require.Equal(t, "https://mcp.example.com/mcp", server.ResourceIdentifier)
		require.Equal(t, []string{"https://mcp.example.com"}, server.ResourceMetadataByPath["/mcp"].AuthorizationServers)
		require.Equal(t, "https://mcp.example.com/api/v1", server.ResourceMetadataByPath["/api/v1"].ResourceIdentifier)
		require.True(t, server.RequireResourceAccessTokens)
		require.Equal(t, "initial-access-token", server.InitialAccessToken)
		require.False(t, server.EnableClientIDMetadataDocuments)
		require.True(t, server.EnableIntrospectionEndpoint)
		require.True(t, server.EnableUserInfoEndpoint)
		require.True(t, server.EnableClientManagementEndpoint)

		require.NotNil(t, settings.Dex)
		require.Equal(t, "dex-secret", settings.Dex.ClientSecret)
		require.Equal(t, []string{"openid", "profile", "email", "groups", "offline_access"}, settings.Dex.Scopes)
		require.Equal(t, "github", settings.Dex.ConnectorID)
		require.NotNil(t, settings.Dex.RootCAs)

		require.Len(t, settings.TrustedIssuers, 1)
		require.Equal(t, "https://issuer.example.com", settings.TrustedIssuers[0].Issuer)
		require.NotNil(t, settings.TrustedIssuers[0].RootCAs)

		require.NotNil(t, settings.Valkey)
		require.Equal(t, "valkey.example.svc:6379", settings.Valkey.Address)
		require.Equal(t, "valkey-password", settings.Valkey.Password)
		require.Equal(t, "mcp-server", settings.Valkey.Username)
		require.Equal(t, "agent-platform:mcp-server:", settings.Valkey.KeyPrefix)
		require.Nil(t, settings.Valkey.TLS)

		require.NotNil(t, settings.Encryptor)
		sealed, err := settings.Encryptor.Encrypt("token")
		require.NoError(t, err)
		encryptor, err := oauthconfig.NewEncryptorFromEnv()
		require.NoError(t, err)
		opened, err := encryptor.Decrypt(sealed)
		require.NoError(t, err)
		require.Equal(t, "token", opened)
	})

	t.Run("Resource Authorization Server for ID-JAGs", func(t *testing.T) {
		setEnv(t, render(t, helm, "id-jag.yaml"), cluster)
		settings, err := oauthconfig.SettingsFromEnv()
		require.NoError(t, err)

		require.True(t, settings.Server.IsJWTAccessTokenFormat())
		require.Len(t, settings.IdPAuthorizationServers, 1)
		idp := settings.IdPAuthorizationServers[0]
		require.Equal(t, "https://dex.example.com", idp.Issuer)
		require.Empty(t, idp.JwksURL, "read from the issuer's metadata")
		require.NotNil(t, idp.RootCAs)
		require.Equal(t, []string{"dex.example.com"}, idp.AllowPrivateIPJWKSHosts)
		require.Empty(t, settings.TrustedIssuers, "an IdP Authorization Server is not a trusted issuer")
		require.Len(t, settings.Server.PreRegisteredClients, 1)
		require.Equal(t, "gateway", settings.Server.PreRegisteredClients[0].ClientID)
		require.Len(t, settings.Server.PreRegisteredClientIDMetadataDocuments, 1)
		require.Equal(t, "https://gateway.example.com/client.json", settings.Server.PreRegisteredClientIDMetadataDocuments[0].ClientID)

		// oauthconfig.Setup would discover the Dex provider, which this test
		// has no network for; the mock provider keeps the rest of the checks.
		config := *settings.Server
		key, ok := settings.Encryptor.AccessTokenSigningKey()
		require.True(t, ok)
		config.AccessTokenSigningKey = key
		config.AccessTokenSigningKeyID = "derived"
		config.AccessTokenSigningAlgorithm = server.SigningAlgorithmES256
		store := memory.New()
		t.Cleanup(store.Stop)
		srv, err := server.New(mock.NewProvider(), store, store, store, &config, nil,
			server.WithIdPAuthorizationServers(settings.IdPAuthorizationServers))
		require.NoError(t, err, "mcp-oauth accepts the rendered combination")
		require.True(t, srv.AcceptsIDJAGs())
	})

	t.Run("google", func(t *testing.T) {
		setEnv(t, render(t, helm, "google.yaml"), cluster)
		settings, err := oauthconfig.SettingsFromEnv()
		require.NoError(t, err)

		require.Nil(t, settings.Dex)
		require.NotNil(t, settings.Google)
		require.Equal(t, "mcp.apps.googleusercontent.com", settings.Google.ClientID)
		require.Equal(t, "google-secret", settings.Google.ClientSecret)
		require.Equal(t, "https://mcp.example.com/oauth/callback", settings.Google.RedirectURL)
		require.Empty(t, settings.TrustedIssuers)
	})

	t.Run("resource binding is the default", func(t *testing.T) {
		setEnv(t, render(t, helm, "google.yaml", "--set", "oauth.resourceServer.requireResourceAccessTokens=true"), cluster)
		settings, err := oauthconfig.SettingsFromEnv()
		require.NoError(t, err)
		require.True(t, settings.Server.RequireResourceAccessTokens)
		require.False(t, settings.Server.RegistrationEnabled())
		require.Empty(t, settings.TrustedIssuers)
		require.NotNil(t, settings.Google)
	})

	t.Run("resource server only", func(t *testing.T) {
		setEnv(t, render(t, helm, "resource-server.yaml"), cluster)
		settings, err := oauthconfig.SettingsFromEnv()
		require.NoError(t, err)

		require.True(t, settings.Server.DisableAuthorizationServer)
		require.Nil(t, settings.Dex)
		require.Nil(t, settings.Google)
		require.Len(t, settings.TrustedIssuers, 1)
		require.Equal(t, []string{"https://mcp.example.com"}, settings.TrustedIssuers[0].AllowedAudiences)
		require.NotNil(t, settings.TrustedIssuers[0].RootCAs)
		require.Equal(t, []string{"https://issuer.example.com"}, settings.Server.ResourceMetadataByPath["/"].AuthorizationServers)

		sealer, err := oauthconfig.NewRequestStateSealerFromEnv()
		require.NoError(t, err)
		require.NotNil(t, sealer, "the generated key seals requestState")
	})

	t.Run("resource server with an encryption key seals requestState", func(t *testing.T) {
		setEnv(t, render(t, helm, "resource-server.yaml", "--set", "oauth.encryptionKey.secretKeyRef.name=storage-key", "--set", "oauth.encryptionKey.secretKeyRef.key=key"), cluster)
		settings, err := oauthconfig.SettingsFromEnv()
		require.NoError(t, err)
		require.True(t, settings.Server.DisableAuthorizationServer)

		sealer, err := oauthconfig.NewRequestStateSealerFromEnv()
		require.NoError(t, err)
		require.NotNil(t, sealer)
	})
}

func run(t *testing.T, name string, args ...string) []byte {
	t.Helper()
	command := exec.CommandContext(t.Context(), name, args...)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	out, err := command.Output()
	require.NoError(t, err, stderr.String())
	return out
}

// render returns the pod spec of the example chart's Deployment, rendered
// with one of its unit-test values files.
func render(t *testing.T, helm, values string, overrides ...string) podSpec {
	t.Helper()
	arguments := []string{"template", "r", chart, "--show-only", "templates/deployment.yaml", "-f", filepath.Join(chart, "tests", "values", values)}
	out := run(t, helm, append(arguments, overrides...)...)
	var deployment struct {
		Spec struct {
			Template struct {
				Spec podSpec `yaml:"spec"`
			} `yaml:"template"`
		} `yaml:"spec"`
	}
	require.NoError(t, yaml.Unmarshal(out, &deployment))
	pod := deployment.Spec.Template.Spec
	pod.fields = map[string]string{
		"metadata.namespace": "ns",
		"metadata.name":      "r-mcp-server-0",
		"spec.nodeName":      "node-1",
	}
	return pod
}

// dependentVariable is a $(VAR) reference, which the kubelet expands from the
// variables defined before it in the container's env.
var dependentVariable = regexp.MustCompile(`\$\([A-Za-z_][A-Za-z0-9_.-]*\)`)

// setEnv writes the files the pod's projected volumes would hold below a
// temporary root, as the kubelet would from cluster, and sets the container's
// environment with its mount paths moved below that root.
func setEnv(t *testing.T, pod podSpec, cluster objects) {
	t.Helper()
	root := t.TempDir()
	require.Len(t, pod.Containers, 1)
	container := pod.Containers[0]
	mounts := map[string]string{}
	for _, mount := range container.VolumeMounts {
		mounts[mount.Name] = mount.MountPath
	}
	for _, volume := range pod.Volumes {
		dir, ok := mounts[volume.Name]
		require.True(t, ok, "volume %s is not mounted", volume.Name)
		for _, source := range volume.Projected.Sources {
			kind, ref := "secret", source.Secret
			if source.ConfigMap != nil {
				kind, ref = "configmap", source.ConfigMap
			}
			require.NotNil(t, ref)
			for _, item := range ref.Items {
				content, ok := cluster[kind+"/"+ref.Name][item.Key]
				require.True(t, ok, "%s/%s has no key %s", kind, ref.Name, item.Key)
				path := filepath.Join(root, dir, item.Path)
				require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
				require.NoError(t, os.WriteFile(path, []byte(content), 0o400))
			}
		}
	}
	// One pass moves every mount path in a value below root, so a path
	// already moved is not moved again when root is below a mount, such as
	// /tmp. Longer mount paths come first, so a nested mount wins.
	dirs := slices.Collect(maps.Values(mounts))
	slices.SortFunc(dirs, func(a, b string) int { return len(b) - len(a) })
	pairs := make([]string, 0, 2*len(dirs))
	for _, dir := range dirs {
		pairs = append(pairs, dir+"/", filepath.Join(root, dir)+"/")
	}
	moveBelowRoot := strings.NewReplacer(pairs...)
	defined := map[string]string{}
	for _, env := range container.Env {
		value := env.Value
		if path := env.ValueFrom.FieldRef.FieldPath; path != "" {
			field, ok := pod.fields[path]
			require.True(t, ok, "env %s reads field %s, which the test pod has no value for", env.Name, path)
			value = field
		}
		value = dependentVariable.ReplaceAllStringFunc(value, func(reference string) string {
			if resolved, ok := defined[reference[2:len(reference)-1]]; ok {
				return resolved
			}
			return reference
		})
		value = moveBelowRoot.Replace(value)
		defined[env.Name] = value
		t.Setenv(env.Name, value)
	}
}

func certificateAuthority(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "helm-mcp-lib test CA"},
		NotBefore:             time.Now(),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}
