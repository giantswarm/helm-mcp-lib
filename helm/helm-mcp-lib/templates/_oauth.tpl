{{/*
Container env entries for mcp-oauth's oauthconfig.SettingsFromEnv, from
.Values.oauth over the library's defaults. Call with the root context:

  env:
    {{- include "helm-mcp-lib.oauth.env" . | nindent 12 }}
*/}}
{{- define "helm-mcp-lib.oauth.env" -}}
{{- if (include "helm-mcp-lib.oauth.values" . | fromJson).enabled -}}
{{- toYaml (include "helm-mcp-lib.oauth.settings" . | fromJson).env -}}
{{- end -}}
{{- end -}}

{{/*
The container volumeMount of the files the `_FILE` variables name.
*/}}
{{- define "helm-mcp-lib.oauth.volumeMounts" -}}
{{- if and (include "helm-mcp-lib.oauth.values" . | fromJson).enabled (include "helm-mcp-lib.oauth.settings" . | fromJson).sources -}}
- name: oauth
  mountPath: {{ include "helm-mcp-lib.oauth.dir" . }}
  readOnly: true
{{- end -}}
{{- end -}}

{{/*
The pod volume with the files the `_FILE` variables name. The files are
0440: the pod needs an fsGroup for a non-root server to read them, and
mcp-oauth warns on world-readable secret files.
*/}}
{{- define "helm-mcp-lib.oauth.volumes" -}}
{{- if (include "helm-mcp-lib.oauth.values" . | fromJson).enabled -}}
{{- with (include "helm-mcp-lib.oauth.settings" . | fromJson).sources -}}
- name: oauth
  projected:
    defaultMode: 0440
    sources:
      {{- toYaml . | nindent 6 }}
{{- end -}}
{{- end -}}
{{- end -}}

{{/*
The defaults of .Values.oauth. schemas/oauth.schema.json documents the same
values as its `default`s.
*/}}
{{- define "helm-mcp-lib.oauth.defaults" -}}
enabled: true
encryptionKey:
  secretKeyRef:
    name: ""
    key: encryption-key
resourceServer:
  resource: ""
  additionalResources: []
  authorizationServers: []
  trustedIssuers: []
  requireResourceAccessTokens: true
authorizationServer:
  enabled: true
  issuer: ""
  openIDProvider:
    type: ""
    issuer: ""
    client:
      id: ""
      secretKeyRef:
        name: ""
        key: client-secret
    scopes: []
    connectorID: ""
    certificateAuthority:
      secretKeyRef:
        name: ""
        key: ca.crt
  dynamicClientRegistration:
    enabled: false
    initialAccessToken:
      secretKeyRef:
        name: ""
        key: token
  clientIDMetadataDocuments:
    enabled: true
  endpoints:
    introspection: false
    userinfo: false
    clientConfiguration: false
  storage:
    type: memory
    valkey:
      address: ""
      tls: true
      password:
        secretKeyRef:
          name: ""
          key: password
{{- end -}}

{{/*
.Values.oauth over the defaults, as JSON; a missing .Values.oauth is all
defaults. mergeOverwrite keeps every key .Values.oauth sets, false, "", 0 and
empty lists included; merge would replace those with the defaults.
*/}}
{{- define "helm-mcp-lib.oauth.values" -}}
{{- toJson (mergeOverwrite (include "helm-mcp-lib.oauth.defaults" . | fromYaml) (.Values.oauth | default dict)) -}}
{{- end -}}

{{- define "helm-mcp-lib.oauth.dir" -}}
/etc/mcp-oauth
{{- end -}}

{{/*
The resolved settings as JSON: {env: [{name, value}], sources: [projected
volume sources]}. Values left empty fall back to global.identity, the
platform's identity contract, and global.domain.
*/}}
{{- define "helm-mcp-lib.oauth.settings" -}}
{{- $oauth := include "helm-mcp-lib.oauth.values" . | fromJson -}}
{{- $resourceServer := $oauth.resourceServer -}}
{{- $authorizationServer := $oauth.authorizationServer -}}
{{- $openIDProvider := $authorizationServer.openIDProvider -}}
{{- $global := .Values.global | default dict -}}
{{- $identity := dig "identity" dict $global -}}
{{- $directory := include "helm-mcp-lib.oauth.dir" . -}}
{{- $env := list -}}
{{- $sources := list -}}

{{- $issuer := $authorizationServer.issuer -}}
{{- with dig "domain" "" $global -}}
{{- $issuer = $issuer | default (printf "https://%s.%s" (include "helm-mcp-lib.fullname" $) .) -}}
{{- end -}}
{{- $issuer = required "oauth.authorizationServer.issuer is required (or set global.domain)" $issuer -}}

{{- $openIDProviderType := $openIDProvider.type | default (dig "type" "" $identity) | default "dex" -}}
{{- $usesOpenIDProvider := or $authorizationServer.enabled (and (not $resourceServer.trustedIssuers) (not $resourceServer.requireResourceAccessTokens)) -}}
{{- if and $usesOpenIDProvider (not (has $openIDProviderType (list "dex" "google"))) -}}
{{- fail "oauth.authorizationServer.openIDProvider.type (or global.identity.type) must be dex or google" -}}
{{- end -}}
{{- $openIDProviderIssuer := $openIDProvider.issuer -}}
{{- $clientID := $openIDProvider.client.id -}}
{{- if eq $openIDProviderType "google" -}}
{{- if and $openIDProvider.issuer (ne $openIDProvider.issuer "https://accounts.google.com") -}}
{{- fail "oauth.authorizationServer.openIDProvider.issuer must be https://accounts.google.com for google" -}}
{{- end -}}
{{- $openIDProviderIssuer = $openIDProviderIssuer | default "https://accounts.google.com" -}}
{{- else -}}
{{- $openIDProviderIssuer = $openIDProviderIssuer | default (dig "issuerUrl" "" $identity) -}}
{{- $clientID = $clientID | default (dig "clientId" "" $identity) -}}
{{- end -}}

{{- $caFile := "" -}}
{{- if and (eq $openIDProviderType "dex") $usesOpenIDProvider -}}
{{- $ca := $openIDProvider.certificateAuthority.secretKeyRef -}}
{{- if not $ca.name -}}
{{- $ca = dict "name" (dig "ca" "secretName" "" $identity) "key" (dig "ca" "key" "" $identity | default "ca.crt") -}}
{{- end -}}
{{- if $ca.name -}}
{{- $sources = append $sources (dict "secret" (dict "name" $ca.name "items" (list (dict "key" (required "oauth.authorizationServer.openIDProvider.certificateAuthority.secretKeyRef.key is required with its name" $ca.key) "path" "openid-provider-ca.crt")))) -}}
{{- $caFile = printf "%s/openid-provider-ca.crt" $directory -}}
{{- end -}}
{{- end -}}

{{- $issuers := list -}}
{{- range $i, $entry := $resourceServer.trustedIssuers -}}
{{- $trustedIssuer := omit $entry "certificateAuthority" -}}
{{- with $entry.certificateAuthority -}}
{{- $path := printf "trusted-issuer-%d-ca.crt" $i -}}
{{- if .secretKeyRef -}}
{{- $sources = append $sources (dict "secret" (dict "name" (required (printf "oauth.resourceServer.trustedIssuers[%d].certificateAuthority.secretKeyRef.name is required" $i) .secretKeyRef.name) "items" (list (dict "key" (.secretKeyRef.key | default "ca.crt") "path" $path)))) -}}
{{- else -}}
{{- $sources = append $sources (dict "configMap" (dict "name" (required (printf "oauth.resourceServer.trustedIssuers[%d].certificateAuthority needs secretKeyRef or configMapKeyRef" $i) (dig "configMapKeyRef" "name" "" .)) "items" (list (dict "key" (dig "configMapKeyRef" "key" "" . | default "ca.crt") "path" $path)))) -}}
{{- end -}}
{{- $_ := set $trustedIssuer "caFile" (printf "%s/%s" $directory $path) -}}
{{- end -}}
{{- $issuers = append $issuers $trustedIssuer -}}
{{- end -}}
{{- if and (not $issuers) (not $resourceServer.requireResourceAccessTokens) -}}
{{- $audiences := list -}}
{{- range concat (list $clientID) (dig "kubernetes" "audiences" list $identity) -}}
{{- if and . (not (has . $audiences)) }}{{ $audiences = append $audiences . }}{{ end -}}
{{- end -}}
{{- if and $audiences $openIDProviderIssuer -}}
{{- $entry := dict "issuer" $openIDProviderIssuer "audiences" $audiences "openIDProvider" true -}}
{{- if eq $openIDProviderType "dex" -}}
{{- /* Dex serves its JWKS at <issuer>/keys and signs ID tokens without a typ header. mcp-oauth does not imply the issuer host for private JWKS addresses, so it is listed. */ -}}
{{- $_ := set $entry "jwksURI" (printf "%s/keys" (trimSuffix "/" $openIDProviderIssuer)) -}}
{{- $_ = set $entry "acceptedTypHeaders" (list "" "JWT") -}}
{{- $_ = set $entry "allowPrivateIPJWKSHosts" (list (urlParse $openIDProviderIssuer).hostname) -}}
{{- with $caFile }}{{ $_ = set $entry "caFile" . }}{{ end -}}
{{- else -}}
{{- $_ := set $entry "jwksURI" "https://www.googleapis.com/oauth2/v3/certs" -}}
{{- $_ = set $entry "acceptedTypHeaders" (list "JWT") -}}
{{- end -}}
{{- $issuers = list $entry -}}
{{- end -}}
{{- end -}}

{{- $env = append $env (dict "name" "OAUTH_ISSUER" "value" $issuer) -}}
{{- with $resourceServer.resource -}}
{{- $env = append $env (dict "name" "OAUTH_RESOURCE" "value" .) -}}
{{- end -}}
{{- with $resourceServer.additionalResources -}}
{{- $resources := list -}}
{{- range . }}{{ $resources = append $resources (dict "resource" .) }}{{ end -}}
{{- $env = append $env (dict "name" "OAUTH_ADDITIONAL_RESOURCES" "value" (toJson $resources)) -}}
{{- end -}}
{{- with $resourceServer.authorizationServers -}}
{{- $env = append $env (dict "name" "OAUTH_AUTHORIZATION_SERVERS" "value" (join "," .)) -}}
{{- end -}}
{{- with $issuers -}}
{{- $env = append $env (dict "name" "OAUTH_TRUSTED_ISSUERS" "value" (toJson .)) -}}
{{- end -}}
{{- $env = append $env (dict "name" "OAUTH_REQUIRE_RESOURCE_ACCESS_TOKENS" "value" (printf "%t" $resourceServer.requireResourceAccessTokens)) -}}

{{- if not $authorizationServer.enabled -}}
{{- if not $issuers -}}
{{- fail "oauth.authorizationServer.enabled false accepts only trusted issuer tokens: set oauth.resourceServer.trustedIssuers, or the OpenID Provider's issuer and client ID it is derived from" -}}
{{- end -}}
{{- if not $resourceServer.authorizationServers -}}
{{- fail "oauth.authorizationServer.enabled false needs oauth.resourceServer.authorizationServers: MCP clients discover the authorization server from the protected resource metadata (RFC 9728), and this server then runs none" -}}
{{- end -}}
{{- $env = append $env (dict "name" "OAUTH_ENABLE_AUTHORIZATION_SERVER" "value" "false") -}}
{{- else -}}
{{- if and $authorizationServer.endpoints.clientConfiguration (not $authorizationServer.dynamicClientRegistration.enabled) -}}
{{- fail "oauth.authorizationServer.endpoints.clientConfiguration requires dynamicClientRegistration.enabled" -}}
{{- end -}}
{{- $secret := $openIDProvider.client.secretKeyRef -}}
{{- if not $secret.name -}}
{{- $secret = dict "name" (dig "existingSecret" "" $identity) "key" (printf "%s-client-secret" $openIDProviderType) -}}
{{- end -}}
{{- $secretName := required "oauth.authorizationServer.openIDProvider.client.secretKeyRef.name (or global.identity.existingSecret) is required with oauth.authorizationServer.enabled" $secret.name -}}
{{- $sources = append $sources (dict "secret" (dict "name" $secretName "items" (list (dict "key" (required "oauth.authorizationServer.openIDProvider.client.secretKeyRef.key is required with its name" $secret.key) "path" "openid-provider-client-secret")))) -}}
{{- $env = append $env (dict "name" "OAUTH_PROVIDER" "value" $openIDProviderType) -}}
{{- if eq $openIDProviderType "google" -}}
{{- if or $openIDProvider.scopes $openIDProvider.connectorID -}}
{{- fail "oauth.authorizationServer.openIDProvider.scopes and connectorID apply to dex only" -}}
{{- end -}}
{{- $env = append $env (dict "name" "OAUTH_GOOGLE_CLIENT_ID" "value" (required "oauth.authorizationServer.openIDProvider.client.id is required for the google provider" $clientID)) -}}
{{- $env = append $env (dict "name" "OAUTH_GOOGLE_CLIENT_SECRET_FILE" "value" (printf "%s/openid-provider-client-secret" $directory)) -}}
{{- $env = append $env (dict "name" "OAUTH_GOOGLE_REDIRECT_URL" "value" (printf "%s/oauth/callback" (trimSuffix "/" $issuer))) -}}
{{- else -}}
{{- $env = append $env (dict "name" "OAUTH_DEX_ISSUER_URL" "value" (required "oauth.authorizationServer.openIDProvider.issuer (or global.identity.issuerUrl) is required for the dex provider" $openIDProviderIssuer)) -}}
{{- $env = append $env (dict "name" "OAUTH_DEX_CLIENT_ID" "value" (required "oauth.authorizationServer.openIDProvider.client.id (or global.identity.clientId) is required for the dex provider" $clientID)) -}}
{{- $env = append $env (dict "name" "OAUTH_DEX_CLIENT_SECRET_FILE" "value" (printf "%s/openid-provider-client-secret" $directory)) -}}
{{- with $openIDProvider.scopes -}}
{{- $env = append $env (dict "name" "OAUTH_DEX_SCOPES" "value" (join "," .)) -}}
{{- end -}}
{{- with $openIDProvider.connectorID -}}
{{- $env = append $env (dict "name" "OAUTH_DEX_CONNECTOR_ID" "value" .) -}}
{{- end -}}
{{- with $caFile -}}
{{- $env = append $env (dict "name" "OAUTH_DEX_CA_FILE" "value" .) -}}
{{- end -}}
{{- end -}}

{{- if not $authorizationServer.dynamicClientRegistration.enabled -}}
{{- $env = append $env (dict "name" "OAUTH_ENABLE_DYNAMIC_CLIENT_REGISTRATION" "value" "false") -}}
{{- end -}}
{{- with $authorizationServer.dynamicClientRegistration.initialAccessToken.secretKeyRef -}}
{{- if .name -}}
{{- $sources = append $sources (dict "secret" (dict "name" .name "items" (list (dict "key" (required "oauth.authorizationServer.dynamicClientRegistration.initialAccessToken.secretKeyRef.key is required with its name" .key) "path" "initial-access-token")))) -}}
{{- $env = append $env (dict "name" "OAUTH_INITIAL_ACCESS_TOKEN_FILE" "value" (printf "%s/initial-access-token" $directory)) -}}
{{- end -}}
{{- end -}}
{{- $env = append $env (dict "name" "OAUTH_ENABLE_CLIENT_ID_METADATA_DOCUMENTS" "value" (printf "%t" $authorizationServer.clientIDMetadataDocuments.enabled)) -}}
{{- if $authorizationServer.endpoints.introspection -}}
{{- $env = append $env (dict "name" "OAUTH_ENABLE_INTROSPECTION_ENDPOINT" "value" "true") -}}
{{- end -}}
{{- if $authorizationServer.endpoints.userinfo -}}
{{- $env = append $env (dict "name" "OAUTH_ENABLE_USERINFO_ENDPOINT" "value" "true") -}}
{{- end -}}
{{- if $authorizationServer.endpoints.clientConfiguration -}}
{{- $env = append $env (dict "name" "OAUTH_ENABLE_CLIENT_CONFIGURATION_ENDPOINT" "value" "true") -}}
{{- end -}}

{{- $storage := $authorizationServer.storage -}}
{{- $env = append $env (dict "name" "OAUTH_STORAGE_BACKEND" "value" $storage.type) -}}
{{- if eq $storage.type "valkey" -}}
{{- $env = append $env (dict "name" "OAUTH_VALKEY_ADDR" "value" (required "oauth.authorizationServer.storage.valkey.address is required with storage type valkey" $storage.valkey.address)) -}}
{{- $env = append $env (dict "name" "OAUTH_VALKEY_TLS" "value" (printf "%t" $storage.valkey.tls)) -}}
{{- with $storage.valkey.password.secretKeyRef -}}
{{- if .name -}}
{{- $sources = append $sources (dict "secret" (dict "name" .name "items" (list (dict "key" (required "oauth.authorizationServer.storage.valkey.password.secretKeyRef.key is required with its name" .key) "path" "valkey-password")))) -}}
{{- $env = append $env (dict "name" "OAUTH_VALKEY_PASSWORD_FILE" "value" (printf "%s/valkey-password" $directory)) -}}
{{- end -}}
{{- end -}}
{{- $_ := required "oauth.encryptionKey.secretKeyRef.name is required with storage type valkey: mcp-oauth stores tokens in Valkey only encrypted" $oauth.encryptionKey.secretKeyRef.name -}}
{{- end -}}
{{- end -}}

{{- /* With the authorization server on or off: mcp-oauth also derives the requestState sealing key of URL mode elicitation from it. */ -}}
{{- with $oauth.encryptionKey.secretKeyRef -}}
{{- if .name -}}
{{- $sources = append $sources (dict "secret" (dict "name" .name "items" (list (dict "key" (required "oauth.encryptionKey.secretKeyRef.key is required with its name" .key) "path" "encryption-key")))) -}}
{{- $env = append $env (dict "name" "OAUTH_ENCRYPTION_KEY_FILE" "value" (printf "%s/encryption-key" $directory)) -}}
{{- end -}}
{{- end -}}

{{- toJson (dict "env" $env "sources" $sources) -}}
{{- end -}}
