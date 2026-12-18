# OAuth templates

| Template | Renders |
| --- | --- |
| `helm-mcp-lib.oauth.env` | the container's `OAUTH_*` env entries |
| `helm-mcp-lib.oauth.volumeMounts` | the `oauth` volume, read-only at `/etc/mcp-oauth` |
| `helm-mcp-lib.oauth.volumes` | the `oauth` projected volume with every Secret and ConfigMap key the env names |
| `helm-mcp-lib.oauth.encryptionKeySecret` | the Secret with the server's generated encryption key |

All four take the root context and render nothing with `oauth.enabled` false. The
volume and its mount are left out when no file is needed.

[`schemas/oauth.schema.json`](../helm/helm-mcp-lib/schemas/oauth.schema.json)
describes each key and the variable it sets.

## Files

The projected volume's files are mode `0440`. The pod's `fsGroup`, which
`podSecurityContext` sets to 1000 by default ([docs/pod.md](pod.md)), lets a non-root
server read them. mcp-oauth warns about secret files that others can read.

| File below `/etc/mcp-oauth` | From | Variable |
| --- | --- | --- |
| `openid-provider-client-secret` | `authorizationServer.openIDProvider.client.secretKeyRef` | `OAUTH_DEX_CLIENT_SECRET_FILE`, `OAUTH_GOOGLE_CLIENT_SECRET_FILE` |
| `openid-provider-ca.crt` | `authorizationServer.openIDProvider.certificateAuthority.secretKeyRef` | `OAUTH_DEX_CA_FILE` |
| `trusted-issuer-<i>-ca.crt` | `resourceServer.trustedIssuers[i].certificateAuthority` | `caFile` of the issuer in `OAUTH_TRUSTED_ISSUERS` |
| `idp-authorization-server-<i>-ca.crt` | `authorizationServer.idPAuthorizationServers[i].certificateAuthority` | `caFile` of the server in `OAUTH_IDP_AUTHORIZATION_SERVERS` |
| `initial-access-token` | `authorizationServer.dynamicClientRegistration.initialAccessToken.secretKeyRef` | `OAUTH_INITIAL_ACCESS_TOKEN_FILE` |
| `valkey-password` | `storage.valkey.password.secretKeyRef` | `OAUTH_VALKEY_PASSWORD_FILE` |
| `encryption-key` | `encryptionKey.secretKeyRef` | `OAUTH_ENCRYPTION_KEY_FILE` |

## Encryption key

Every server has its own encryption key (`OAUTH_ENCRYPTION_KEY_FILE`). mcp-oauth
encrypts stored tokens with it and derives its other keys from it, among them the
key that seals the MCP `requestState` of URL mode elicitation. Do not share one key
between servers.

With `encryptionKey.secretKeyRef.name` empty, the chart generates the key: 32
random bytes in the Secret `<fullname>-oauth-encryption-key`, entry
`encryption-key`, which a chart renders with `helm-mcp-lib.oauth.encryptionKeySecret`.

- The key is read from the live Secret on every upgrade and never replaced. A
  Secret of that name another release holds, or this release's Secret without
  the entry, fails the render.
- The Secret is kept on uninstall (`helm.sh/resource-policy: keep`): a new key
  drops every stored token and `requestState` the old one sealed.
- The pod template carries `checksum/oauth-encryption-key`. A changed checksum
  triggers a rollout according to the workload's update strategy.
- The key is resolved only when the render reaches the cluster: Helm install and
  upgrade, Flux helm-controller, `--dry-run=server`. An offline render
  (`helm template`, `--dry-run=client`) contains no Secret and no checksum, so it
  never carries a key that would replace the live one. Where manifests are rendered
  offline and applied, set `encryptionKey.secretKeyRef` to a Secret managed outside
  the chart.
- In the release namespace, the Helm identity needs `list` on
  `serviceaccounts` to detect a cluster-connected render and `get` on the
  generated Secret to reuse the key. These are the key generator's lookup
  permissions. Set `oauth.encryptionKey.secretKeyRef.name` to use a
  pre-provisioned Secret and skip both lookups.

## Valkey storage

`oauth.storage` is where the server keeps its OAuth state: the tokens and
sessions it issues when its authorization server runs, and the third-party
grants it holds for people, such as a GitHub App's, with or without its own
authorization server. `memory` is per pod: one replica only, and every
restart drops the grants, so people authorize again. A resource server that
holds grants uses Valkey too.

`oauth.authorizationServer.storage`, its earlier place, is deprecated: it
is still read while `oauth.storage` is not set, and setting both fails the
render.

With `oauth.storage.type: valkey`, set the connection's
ACL username in `oauth.storage.valkey.username` and its
password in `oauth.storage.valkey.password.secretKeyRef`.
Set `oauth.storage.valkey.keyPrefix` to the literal prefix
for mcp-oauth's stored keys, including tokens, clients and any third-party
grants stored through the same backend. Empty settings omit the corresponding
environment variables. Without overrides, mcp-oauth uses Valkey's `default`
user and the `mcp:` prefix.

On shared Valkey, provision a separate ACL user and a non-overlapping prefix
per server. Use a prefix without glob characters. For example, use
`agent-platform:skill-manager:` with
the Valkey ACL key pattern `~agent-platform:skill-manager:*`. Valkey enforces
the key and command permissions configured on that user. A user allowed to run
`SCAN` can still list key names outside its prefix. Keep TLS enabled when the
Valkey endpoint supports it.

Replicas of the same server must use the same prefix. Keep the existing
prefix when changing the ACL user. If you also change the prefix, migrate
the existing keys before the rollout or expect clients and users to register
or authorize again. Helm does not provision ACL users or migrate keys.

## Platform defaults

Values left empty fall back to the platform's `global` values:

| Value | Falls back to |
| --- | --- |
| `authorizationServer.issuer` | `https://<fullname>.<global.domain>` |
| `authorizationServer.openIDProvider.type` | `global.identity.type`, else `dex` |
| `authorizationServer.openIDProvider.issuer` | `global.identity.issuerUrl` (dex), `https://accounts.google.com` (google) |
| `authorizationServer.openIDProvider.client.id` | `global.identity.clientId` (dex) |
| `authorizationServer.openIDProvider.client.secretKeyRef` | `global.identity.existingSecret`, key `<type>-client-secret` |
| `authorizationServer.openIDProvider.certificateAuthority.secretKeyRef` | `global.identity.ca.secretName` and `global.identity.ca.key` (dex) |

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

Only the issuers listed in `resourceServer.trustedIssuers` are trusted; nothing is
derived from the OpenID Provider or `global.identity`. `requireResourceAccessTokens: false`
relaxes only their tokens, so the chart refuses it without `trustedIssuers`. A server that still accepts the
person's ID token, forwarded by a client such as muster, lists the OpenID Provider
explicitly while its clients move to tokens issued for its resource:

```yaml
oauth:
  resourceServer:
    requireResourceAccessTokens: false
    trustedIssuers:
      - issuer: https://dex.example.com
        jwksURI: https://dex.example.com/keys
        audiences: [muster]
        openIDProvider: true
        acceptedTypHeaders: ["", "JWT"]
        allowPrivateIPJWKSHosts: [dex.example.com]
        certificateAuthority:
          secretKeyRef: {name: dex-ca, key: ca.crt}
```

An ID token's `aud` is the client ID it was issued to
([OpenID Connect Core 1.0 section 2](https://openid.net/specs/openid-connect-core-1_0.html#IDToken)),
so `audiences` lists the clients whose ID tokens are accepted. Dex keeps the requesting
client in `aud` when it adds a cross-client audience, so a forwarding client is listed
by its own client ID. Dex ID tokens carry no `typ` or `JWT`, and Dex serves its keys at
`<issuer>/keys`.

This does not satisfy MCP's requirement that bearer access tokens be issued for the MCP
server, nor its ban on passing a received token on: `openIDProvider` exposes the ID token
to the server for forwarding. mcp-oauth 2.0 removes it. A new consumer uses the default
and obtains a token for its resource, for example by exchanging an ID-JAG
([Accepting ID-JAGs](#accepting-id-jags)).

The requirements are in [MCP authorization security considerations](https://github.com/modelcontextprotocol/modelcontextprotocol/blob/main/docs/specification/2026-07-28/basic/authorization/security-considerations.mdx)
and [RFC 8707 section 2](https://www.rfc-editor.org/rfc/rfc8707.html#section-2).

## Accepting ID-JAGs

With the MCP [Enterprise-Managed Authorization](https://modelcontextprotocol.io/extensions/auth/enterprise-managed-authorization)
extension, a client gets an Identity Assertion JWT Authorization Grant (ID-JAG)
from the organization's IdP and exchanges it at this server for an access token
([draft-ietf-oauth-identity-assertion-authz-grant section 4.4](https://datatracker.ietf.org/doc/html/draft-ietf-oauth-identity-assertion-authz-grant#section-4.4)).
This server is then the Resource Authorization Server, and the IdP an IdP
Authorization Server. List the IdP in
`authorizationServer.idPAuthorizationServers` and register the client, either in
`authorizationServer.preRegisteredClients` or as a document in
`authorizationServer.clientIDMetadataDocuments.preRegistered`.

mcp-oauth adds two requirements the draft leaves open:
`authorizationServer.accessTokenFormat: jwt`, and clients that authenticate
with `private_key_jwt` and are allowed the
`urn:ietf:params:oauth:grant-type:jwt-bearer` grant.

```yaml
oauth:
  authorizationServer:
    accessTokenFormat: jwt
    idPAuthorizationServers:
      - issuer: https://dex.example.com
        certificateAuthority:
          secretKeyRef:
            name: dex-ca
```

Without `jwksURI`, mcp-oauth reads the JWKS URL from the issuer's metadata.
Listing an IdP does not accept its bearer tokens: that takes an entry in
`resourceServer.trustedIssuers` as well. JWT access tokens are signed with a key
derived from the encryption key, so replacing the key invalidates the access
tokens already issued.

The client lists are passed to mcp-oauth as written. In YAML, quote a JWK's `"y"`
key: Helm reads a bare `y` as the boolean `true`.

## Names and contracts

Chart keys configure mcp-oauth; they are not OAuth metadata sent on the wire.

| Chart term | Source and meaning |
| --- | --- |
| `resourceServer`, `authorizationServer` | RFC 6749 section 1.1 roles |
| `authorizationServer.openIDProvider`, `issuer` | OpenID Connect Core 1.0 section 1.2: the OpenID Provider people sign in with and its Issuer Identifier; this server is its Relying Party |
| `resource`, `authorizationServers` | RFC 9728 protected resource metadata fields `resource` and `authorization_servers` |
| `dynamicClientRegistration`, `initialAccessToken` | RFC 7591 registration and its initial access token |
| `clientIDMetadataDocuments` | MCP Client ID Metadata Documents; URL client identifiers |
| `clientIDMetadataDocuments.preRegistered` | draft-ietf-oauth-client-id-metadata-document section 9.2, Pre-Registering Client Identifier URLs: mcp-oauth uses each document as written and never fetches it |
| `preRegisteredClients` | MCP client registration's Pre-registration: confidential clients registered out of band, written as RFC 7591 client metadata |
| `idPAuthorizationServers` | draft-ietf-oauth-identity-assertion-authz-grant section 2.1 IdP Authorization Server: the issuers whose ID-JAGs this server, as Resource Authorization Server, accepts (section 4.4.1) |
| `accessTokenFormat` | mcp-oauth configuration name: `opaque`, or `jwt` for RFC 9068 JWT access tokens (RFC 6749 section 1.4 leaves the format to the server) |
| `clientConfiguration` | RFC 7592 client configuration endpoint |
| `trustedIssuers`, `jwksURI`, `openIDProvider`, `requireResourceAccessTokens` | mcp-oauth configuration names, not standardized OAuth metadata fields; `openIDProvider` accepts the issuer's ID tokens as bearer tokens and exposes them for forwarding |
| `secretKeyRef`, `configMapKeyRef` | Kubernetes key references in the release namespace |

The supported OpenID Provider types are Dex and Google. Google has a fixed issuer;
`openIDProvider.issuer` cannot select another provider under that type.

## Checks at render time

Rendering fails without an issuer, without a client secret while the authorization
server runs, with Valkey storage but no address or no encryption key, with Dex-only
settings (`scopes`, `connectorID`) for google, and for a resource server only
(`authorizationServer.enabled` false) without trusted issuers or advertised
authorization servers. mcp-oauth checks the rest when it loads the variables.
