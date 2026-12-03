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

The projected volume's files are mode `0440`: set the pod's `fsGroup` so a non-root
server can read them. mcp-oauth warns about secret files that others can read.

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
| `resourceServer.trustedIssuers` | the upstream provider as `openIDProvider`, accepting its ID tokens for the client ID and `global.identity.kubernetes.audiences` |

The trusted issuers and their CAs are trust anchors: whoever can change them can get
tokens accepted. Set them only from the release's own values or from a GitOps-managed
ConfigMap in a namespace only installation administrators write.

## Checks at render time

Rendering fails without an issuer, without a client secret while the authorization
server runs, with Valkey storage but no address or no encryption key, with Dex-only
settings (`scopes`, `connectorID`) for google, and for a resource server only
(`authorizationServer.enabled` false) without trusted issuers or advertised
authorization servers. mcp-oauth checks the rest when it loads the variables.
