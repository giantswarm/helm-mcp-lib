# OAuth templates

| Template | Renders |
| --- | --- |
| `helm-mcp-lib.oauth.env` | the container's `OAUTH_*` env entries |
| `helm-mcp-lib.oauth.volumeMounts` | the `oauth` volume, read-only at `/etc/mcp-oauth` |
| `helm-mcp-lib.oauth.volumes` | the `oauth` projected volume with every Secret and ConfigMap key the env names |

All three take the root context and render nothing with `oauth.enabled` false. The
volume and its mount are left out when no file is needed.

[`schemas/oauth.schema.json`](../helm/helm-mcp-lib/schemas/oauth.schema.json)
describes each key and the variable it sets.

## Files

The projected volume's files are mode `0440`. The pod's `fsGroup`, which
`podSecurityContext` sets to 1000 by default ([docs/pod.md](pod.md)), lets a non-root
server read them. mcp-oauth warns about secret files that others can read.

| File below `/etc/mcp-oauth` | From | Variable |
| --- | --- | --- |
| `upstream-client-secret` | `authorizationServer.upstream.client.secretKeyRef` | `OAUTH_DEX_CLIENT_SECRET_FILE`, `OAUTH_GOOGLE_CLIENT_SECRET_FILE` |
| `upstream-ca.crt` | `authorizationServer.upstream.certificateAuthority.secretKeyRef` | `OAUTH_DEX_CA_FILE` |
| `trusted-issuer-<i>-ca.crt` | `resourceServer.trustedIssuers[i].certificateAuthority` | `caFile` of the issuer in `OAUTH_TRUSTED_ISSUERS` |
| `initial-access-token` | `authorizationServer.dynamicClientRegistration.initialAccessToken.secretKeyRef` | `OAUTH_INITIAL_ACCESS_TOKEN_FILE` |
| `valkey-password` | `authorizationServer.storage.valkey.password.secretKeyRef` | `OAUTH_VALKEY_PASSWORD_FILE` |
| `encryption-key` | `authorizationServer.storage.encryptionKey.secretKeyRef` | `OAUTH_ENCRYPTION_KEY_FILE` |

## Platform defaults

Values left empty fall back to the platform's `global` values:

| Value | Falls back to |
| --- | --- |
| `authorizationServer.issuer` | `https://<fullname>.<global.domain>` |
| `authorizationServer.upstream.type` | `global.identity.type`, else `dex` |
| `authorizationServer.upstream.issuer` | `global.identity.issuerUrl` (dex), `https://accounts.google.com` (google) |
| `authorizationServer.upstream.client.id` | `global.identity.clientId` (dex) |
| `authorizationServer.upstream.client.secretKeyRef` | `global.identity.existingSecret`, key `<type>-client-secret` |
| `authorizationServer.upstream.certificateAuthority.secretKeyRef` | `global.identity.ca.secretName` and `global.identity.ca.key` (dex) |
| `resourceServer.trustedIssuers` | none by default; with `requireResourceAccessTokens: false`, the upstream provider as `openIDProvider`, accepting its ID tokens for the client ID and `global.identity.kubernetes.audiences` |

The trusted issuers and their CAs are trust anchors: whoever can change them can get
tokens accepted. Set them only from the release's own values or from a GitOps-managed
ConfigMap in a namespace only installation administrators write.

## Authorization policy

The default requires access tokens issued for the protected resource. Signing in
through Dex or Google does not automatically make that provider a trusted issuer
for inbound bearers. Inbound bearer access tokens must name the resource as
their audience. With the authorization server enabled, trusted issuers can also
validate RFC 8693 subject tokens for exchange, whose audiences can differ.
These settings use mcp-oauth's existing validation;
the chart implements no token validation or OAuth endpoints itself.

Dynamic Client Registration is off by default; Client ID Metadata Documents are
on. Enable registration explicitly for a client that needs it. MCP permits Dynamic
Client Registration but does not require every authorization server to offer it.

The platform's existing direct ID-token login is available explicitly:

```yaml
oauth:
  resourceServer:
    requireResourceAccessTokens: false
```

That compatibility mode accepts tokens issued for the upstream sign-in client and
the configured Kubernetes audiences. It does not satisfy MCP's requirement that
bearer access tokens be issued for the MCP server. A new consumer should use the
default and obtain a token for its resource. A chart migrating existing clients
must choose its compatibility policy explicitly.

The requirements are in [MCP authorization security considerations](https://github.com/modelcontextprotocol/modelcontextprotocol/blob/main/docs/specification/2026-07-28/basic/authorization/security-considerations.mdx)
and [RFC 8707 section 2](https://www.rfc-editor.org/rfc/rfc8707.html#section-2).

## Calls as the caller

`oauth.downstream.enabled` (default `false`) says the server calls the Kubernetes API
as the caller, with the caller's token, so the caller's RBAC governs and the server
holds no Kubernetes permissions of its own. The apiserver must trust the issuer and
the token's audience. The library renders nothing for it: each server's chart maps
it to the server's own flag, and may default it to `true`.

## Names and contracts

Chart keys configure mcp-oauth; they are not OAuth metadata sent on the wire.

| Chart term | Source and meaning |
| --- | --- |
| `resourceServer`, `authorizationServer` | RFC 6749 section 1.1 roles; the upstream provider is a separate OpenID Provider |
| `resource`, `authorizationServers` | RFC 9728 protected resource metadata fields `resource` and `authorization_servers` |
| `dynamicClientRegistration`, `initialAccessToken` | RFC 7591 registration and its initial access token |
| `clientIDMetadataDocuments` | MCP Client ID Metadata Documents; URL client identifiers |
| `clientConfiguration` | RFC 7592 client configuration endpoint |
| `trustedIssuers`, `jwksURI`, `openIDProvider`, `requireResourceAccessTokens` | mcp-oauth configuration names, not standardized OAuth metadata fields; `openIDProvider` marks an accepted provider ID token for application context |
| `secretKeyRef`, `configMapKeyRef` | Kubernetes key references in the release namespace |

The supported upstream types are Dex and Google. Google has a fixed issuer;
`upstream.issuer` cannot select another provider under that type.

## Checks at render time

Rendering fails without an issuer, without a client secret while the authorization
server runs, with Valkey storage but no address or no encryption key, with Dex-only
settings (`scopes`, `connectorID`) for google, and for a resource server only
(`authorizationServer.enabled` false) without trusted issuers or advertised
authorization servers. mcp-oauth checks the rest when it loads the variables.
