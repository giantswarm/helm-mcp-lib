package test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/giantswarm/mcp-oauth/oauthconfig"
	"github.com/giantswarm/mcp-oauth/security"
	"github.com/giantswarm/mcp-oauth/server"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
	"github.com/stretchr/testify/require"
)

func TestRenderedResourceServerProtectsMCPRequests(t *testing.T) {
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	const keyID = "access-token-key"
	keys := jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: privateKey.Public(), KeyID: keyID, Algorithm: "RS256", Use: "sig"}}}
	jwksServer := httptest.NewTLSServer(http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) {
		response.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(response).Encode(keys); err != nil {
			t.Errorf("encode JWKS: %v", err)
		}
	}))
	t.Cleanup(jwksServer.Close)
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: jwksServer.Certificate().Raw})
	values := filepath.Join(t.TempDir(), "values.yaml")
	require.NoError(t, os.WriteFile(values, []byte("oauth:\n  resourceServer:\n    resource: https://mcp.example.com/mcp\n    trustedIssuers:\n      - issuer: https://issuer.example.com\n        jwksURI: "+jwksServer.URL+"\n        audiences: [https://mcp.example.com/mcp]\n        certificateAuthority:\n          configMapKeyRef:\n            name: issuer-ca\n            key: ca.crt\n"), 0o600))
	run(t, "helm", "dependency", "update", chart, "--skip-refresh")
	encryptionKey := make([]byte, 32)
	_, _ = rand.Read(encryptionKey)
	setEnv(t, render(t, "helm", "resource-server.yaml", "-f", values), objects{
		"configmap/issuer-ca":                      {"ca.crt": string(ca)},
		"secret/r-mcp-server-oauth-encryption-key": {"encryption-key": base64.StdEncoding.EncodeToString(encryptionKey)},
	})
	settings, err := oauthconfig.SettingsFromEnv()
	require.NoError(t, err)
	require.True(t, settings.Server.RequireResourceAccessTokens)
	require.NotNil(t, settings.TrustedIssuers[0].RootCAs)
	// The loopback JWKS fixture is outside the private-host allowlist's scope.
	settings.TrustedIssuers[0].AllowPrivateIPJWKS = true //nolint:staticcheck
	var audit bytes.Buffer
	auditor := security.NewAuditor(slog.New(slog.NewJSONHandler(&audit, nil)), true)
	runtime, cleanup, err := oauthconfig.Setup(settings, server.WithAuditor(auditor))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, cleanup(context.WithoutCancel(t.Context()))) })
	mux := http.NewServeMux()
	runtime.Handler.RegisterProtectedResourceMetadataRoutes(mux, "/mcp")
	mcpService := mcpserver.NewMCPServer("chart-integration", "0.1.0")
	transport := mcpserver.NewStreamableHTTPServer(mcpService, mcpserver.WithStateLess(true), mcpserver.WithDisableStreaming(true))
	mux.Handle("/mcp", runtime.Handler.ValidateToken(transport))
	listener := httptest.NewServer(mux)
	t.Cleanup(listener.Close)

	metadataResponse, err := listener.Client().Get(listener.URL + "/.well-known/oauth-protected-resource/mcp")
	require.NoError(t, err)
	var metadata struct {
		Resource             string   `json:"resource"`
		AuthorizationServers []string `json:"authorization_servers"`
	}
	require.Equal(t, http.StatusOK, metadataResponse.StatusCode)
	require.NoError(t, json.NewDecoder(metadataResponse.Body).Decode(&metadata))
	require.NoError(t, metadataResponse.Body.Close())
	require.Equal(t, "https://mcp.example.com/mcp", metadata.Resource)
	require.Equal(t, []string{"https://issuer.example.com"}, metadata.AuthorizationServers)

	var rejectionBody, rejectionChallenge string
	requestMetadata := &mcp.Meta{}
	requestMetadata.SetProtocolVersion(mcp.ProtocolVersion20260728)
	requestMetadata.SetClientInfo(mcp.Implementation{Name: "chart-test", Version: "0.1.0"})
	requestMetadata.SetClientCapabilities(mcp.ClientCapabilities{})
	encodedRequest, err := json.Marshal(map[string]any{"jsonrpc": mcp.JSONRPC_VERSION, "id": 1, "method": mcp.MethodServerDiscover, "params": mcp.DiscoverParams{Meta: requestMetadata}})
	require.NoError(t, err)
	for _, scenario := range []struct {
		name      string
		audience  string
		tokenType string
		status    int
		reason    string
	}{
		{name: "resource access token", audience: metadata.Resource, tokenType: "at+jwt", status: http.StatusOK},
		{name: "another resource", audience: "https://other.example.com/mcp", tokenType: "at+jwt", status: http.StatusUnauthorized, reason: "trusted_issuer_jwt_invalid"},
		{name: "ID token", audience: metadata.Resource, tokenType: "JWT", status: http.StatusUnauthorized, reason: "trusted_issuer_typ_invalid"},
		{name: "missing bearer", status: http.StatusUnauthorized},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			audit.Reset()
			request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, listener.URL+"/mcp", bytes.NewReader(encodedRequest))
			require.NoError(t, err)
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Accept", "application/json, text/event-stream")
			request.Header.Set(mcp.HeaderProtocolVersion, mcp.ProtocolVersion20260728)
			request.Header.Set(mcp.HeaderMethod, string(mcp.MethodServerDiscover))
			if scenario.audience != "" {
				signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: privateKey, KeyID: keyID}}, (&jose.SignerOptions{}).WithType(jose.ContentType(scenario.tokenType)))
				require.NoError(t, err)
				bearer, err := jwt.Signed(signer).Claims(jwt.Claims{Issuer: "https://issuer.example.com", Subject: "caller", Audience: jwt.Audience{scenario.audience}, Expiry: jwt.NewNumericDate(time.Now().Add(time.Hour)), IssuedAt: jwt.NewNumericDate(time.Now()), ID: "access-token"}).Serialize()
				require.NoError(t, err)
				request.Header.Set("Authorization", "Bearer "+bearer)
			}
			response, err := listener.Client().Do(request)
			require.NoError(t, err)
			body, err := io.ReadAll(response.Body)
			require.NoError(t, err)
			require.NoError(t, response.Body.Close())
			require.Equal(t, scenario.status, response.StatusCode, string(body))
			if scenario.status == http.StatusOK {
				var reply struct {
					Result struct {
						SupportedVersions []string `json:"supportedVersions"`
					} `json:"result"`
				}
				require.NoError(t, json.Unmarshal(body, &reply))
				require.Contains(t, reply.Result.SupportedVersions, "2026-07-28")
			} else {
				require.Contains(t, response.Header.Get("WWW-Authenticate"), `resource_metadata="https://mcp.example.com/.well-known/oauth-protected-resource/mcp"`)
				if scenario.reason != "" {
					var record struct {
						Audit struct {
							EventType string `json:"event_type"`
							Details   struct {
								Reason string `json:"reason"`
							} `json:"details"`
						} `json:"audit"`
					}
					require.NoError(t, json.Unmarshal(bytes.TrimSpace(audit.Bytes()), &record))
					require.Equal(t, security.EventAuthFailure, record.Audit.EventType)
					require.Equal(t, scenario.reason, record.Audit.Details.Reason)
					if rejectionBody == "" {
						rejectionBody, rejectionChallenge = string(body), response.Header.Get("WWW-Authenticate")
					} else {
						require.Equal(t, rejectionBody, string(body))
						require.Equal(t, rejectionChallenge, response.Header.Get("WWW-Authenticate"))
					}
				}
			}
		})
	}
}
