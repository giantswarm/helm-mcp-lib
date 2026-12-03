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
resourceServer:
  resource: ""
  additionalResources: []
  authorizationServers: []
  trustedIssuers: []
  requireResourceAccessTokens: false
authorizationServer:
  enabled: true
  issuer: ""
  upstream:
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
    enabled: true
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
    encryptionKey:
      secretKeyRef:
        name: ""
        key: encryption-key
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
{{- $o := include "helm-mcp-lib.oauth.values" . | fromJson -}}
{{- $rs := $o.resourceServer -}}
{{- $as := $o.authorizationServer -}}
{{- $up := $as.upstream -}}
{{- $global := .Values.global | default dict -}}
{{- $g := dig "identity" dict $global -}}
{{- $dir := include "helm-mcp-lib.oauth.dir" . -}}
{{- $env := list -}}
{{- $sources := list -}}

{{- $issuer := $as.issuer -}}
{{- with dig "domain" "" $global -}}
{{- $issuer = $issuer | default (printf "https://%s.%s" (include "helm-mcp-lib.fullname" $) .) -}}
{{- end -}}
{{- $issuer = required "oauth.authorizationServer.issuer is required (or set global.domain)" $issuer -}}

{{- $type := $up.type | default (dig "type" "" $g) | default "dex" -}}
{{- $upstreamIssuer := $up.issuer -}}
{{- $clientID := $up.client.id -}}
{{- if eq $type "google" -}}
{{- $upstreamIssuer = $upstreamIssuer | default "https://accounts.google.com" -}}
{{- else -}}
{{- $upstreamIssuer = $upstreamIssuer | default (dig "issuerUrl" "" $g) -}}
{{- $clientID = $clientID | default (dig "clientId" "" $g) -}}
{{- end -}}

{{- $caFile := "" -}}
{{- if eq $type "dex" -}}
{{- $ca := $up.certificateAuthority.secretKeyRef -}}
{{- if not $ca.name -}}
{{- $ca = dict "name" (dig "ca" "secretName" "" $g) "key" (dig "ca" "key" "" $g | default "ca.crt") -}}
{{- end -}}
{{- if $ca.name -}}
{{- $sources = append $sources (dict "secret" (dict "name" $ca.name "items" (list (dict "key" (required "oauth.authorizationServer.upstream.certificateAuthority.secretKeyRef.key is required with its name" $ca.key) "path" "upstream-ca.crt")))) -}}
{{- $caFile = printf "%s/upstream-ca.crt" $dir -}}
{{- end -}}
{{- end -}}

{{- $issuers := list -}}
{{- range $i, $entry := $rs.trustedIssuers -}}
{{- $out := omit $entry "certificateAuthority" -}}
{{- with $entry.certificateAuthority -}}
{{- $path := printf "trusted-issuer-%d-ca.crt" $i -}}
{{- if .secretKeyRef -}}
{{- $sources = append $sources (dict "secret" (dict "name" (required (printf "oauth.resourceServer.trustedIssuers[%d].certificateAuthority.secretKeyRef.name is required" $i) .secretKeyRef.name) "items" (list (dict "key" (.secretKeyRef.key | default "ca.crt") "path" $path)))) -}}
{{- else -}}
{{- $sources = append $sources (dict "configMap" (dict "name" (required (printf "oauth.resourceServer.trustedIssuers[%d].certificateAuthority needs secretKeyRef or configMapKeyRef" $i) (dig "configMapKeyRef" "name" "" .)) "items" (list (dict "key" (dig "configMapKeyRef" "key" "" . | default "ca.crt") "path" $path)))) -}}
{{- end -}}
{{- $_ := set $out "caFile" (printf "%s/%s" $dir $path) -}}
{{- end -}}
{{- $issuers = append $issuers $out -}}
{{- end -}}
{{- if not $issuers -}}
{{- $audiences := list -}}
{{- range concat (list $clientID) (dig "kubernetes" "audiences" list $g) -}}
{{- if and . (not (has . $audiences)) }}{{ $audiences = append $audiences . }}{{ end -}}
{{- end -}}
{{- if and $audiences $upstreamIssuer -}}
{{- $entry := dict "issuer" $upstreamIssuer "audiences" $audiences "openIDProvider" true -}}
{{- if eq $type "dex" -}}
{{- /* Dex serves its JWKS at <issuer>/keys and signs ID tokens without a typ header. mcp-oauth does not imply the issuer host for private JWKS addresses, so it is listed. */ -}}
{{- $_ := set $entry "jwksURI" (printf "%s/keys" (trimSuffix "/" $upstreamIssuer)) -}}
{{- $_ = set $entry "acceptedTypHeaders" (list "" "JWT") -}}
{{- $_ = set $entry "allowPrivateIPJWKSHosts" (list (urlParse $upstreamIssuer).hostname) -}}
{{- with $caFile }}{{ $_ = set $entry "caFile" . }}{{ end -}}
{{- else -}}
{{- $_ := set $entry "jwksURI" "https://www.googleapis.com/oauth2/v3/certs" -}}
{{- $_ = set $entry "acceptedTypHeaders" (list "JWT") -}}
{{- end -}}
{{- $issuers = list $entry -}}
{{- end -}}
{{- end -}}

{{- $env = append $env (dict "name" "OAUTH_ISSUER" "value" $issuer) -}}
{{- with $rs.resource -}}
{{- $env = append $env (dict "name" "OAUTH_RESOURCE" "value" .) -}}
{{- end -}}
{{- with $rs.additionalResources -}}
{{- $resources := list -}}
{{- range . }}{{ $resources = append $resources (dict "resource" .) }}{{ end -}}
{{- $env = append $env (dict "name" "OAUTH_ADDITIONAL_RESOURCES" "value" (toJson $resources)) -}}
{{- end -}}
{{- with $rs.authorizationServers -}}
{{- $env = append $env (dict "name" "OAUTH_AUTHORIZATION_SERVERS" "value" (join "," .)) -}}
{{- end -}}
{{- with $issuers -}}
{{- $env = append $env (dict "name" "OAUTH_TRUSTED_ISSUERS" "value" (toJson .)) -}}
{{- end -}}
{{- if $rs.requireResourceAccessTokens -}}
{{- $env = append $env (dict "name" "OAUTH_REQUIRE_RESOURCE_ACCESS_TOKENS" "value" "true") -}}
{{- end -}}

{{- if not $as.enabled -}}
{{- if not $issuers -}}
{{- fail "oauth.authorizationServer.enabled false accepts only trusted issuer tokens: set oauth.resourceServer.trustedIssuers, or the upstream issuer and client ID it is derived from" -}}
{{- end -}}
{{- if not $rs.authorizationServers -}}
{{- fail "oauth.authorizationServer.enabled false needs oauth.resourceServer.authorizationServers: MCP clients discover the authorization server from the protected resource metadata (RFC 9728), and this server then runs none" -}}
{{- end -}}
{{- $env = append $env (dict "name" "OAUTH_ENABLE_AUTHORIZATION_SERVER" "value" "false") -}}
{{- else -}}
{{- $secret := $up.client.secretKeyRef -}}
{{- if not $secret.name -}}
{{- $secret = dict "name" (dig "existingSecret" "" $g) "key" (printf "%s-client-secret" $type) -}}
{{- end -}}
{{- $secretName := required "oauth.authorizationServer.upstream.client.secretKeyRef.name (or global.identity.existingSecret) is required with oauth.authorizationServer.enabled" $secret.name -}}
{{- $sources = append $sources (dict "secret" (dict "name" $secretName "items" (list (dict "key" (required "oauth.authorizationServer.upstream.client.secretKeyRef.key is required with its name" $secret.key) "path" "upstream-client-secret")))) -}}
{{- $env = append $env (dict "name" "OAUTH_PROVIDER" "value" $type) -}}
{{- if eq $type "google" -}}
{{- if or $up.scopes $up.connectorID -}}
{{- fail "oauth.authorizationServer.upstream.scopes and connectorID apply to dex only" -}}
{{- end -}}
{{- $env = append $env (dict "name" "OAUTH_GOOGLE_CLIENT_ID" "value" (required "oauth.authorizationServer.upstream.client.id is required for the google provider" $clientID)) -}}
{{- $env = append $env (dict "name" "OAUTH_GOOGLE_CLIENT_SECRET_FILE" "value" (printf "%s/upstream-client-secret" $dir)) -}}
{{- $env = append $env (dict "name" "OAUTH_GOOGLE_REDIRECT_URL" "value" (printf "%s/oauth/callback" (trimSuffix "/" $issuer))) -}}
{{- else -}}
{{- $env = append $env (dict "name" "OAUTH_DEX_ISSUER_URL" "value" (required "oauth.authorizationServer.upstream.issuer (or global.identity.issuerUrl) is required for the dex provider" $upstreamIssuer)) -}}
{{- $env = append $env (dict "name" "OAUTH_DEX_CLIENT_ID" "value" (required "oauth.authorizationServer.upstream.client.id (or global.identity.clientId) is required for the dex provider" $clientID)) -}}
{{- $env = append $env (dict "name" "OAUTH_DEX_CLIENT_SECRET_FILE" "value" (printf "%s/upstream-client-secret" $dir)) -}}
{{- with $up.scopes -}}
{{- $env = append $env (dict "name" "OAUTH_DEX_SCOPES" "value" (join "," .)) -}}
{{- end -}}
{{- with $up.connectorID -}}
{{- $env = append $env (dict "name" "OAUTH_DEX_CONNECTOR_ID" "value" .) -}}
{{- end -}}
{{- with $caFile -}}
{{- $env = append $env (dict "name" "OAUTH_DEX_CA_FILE" "value" .) -}}
{{- end -}}
{{- end -}}

{{- if not $as.dynamicClientRegistration.enabled -}}
{{- $env = append $env (dict "name" "OAUTH_ENABLE_DYNAMIC_CLIENT_REGISTRATION" "value" "false") -}}
{{- end -}}
{{- with $as.dynamicClientRegistration.initialAccessToken.secretKeyRef -}}
{{- if .name -}}
{{- $sources = append $sources (dict "secret" (dict "name" .name "items" (list (dict "key" (required "oauth.authorizationServer.dynamicClientRegistration.initialAccessToken.secretKeyRef.key is required with its name" .key) "path" "initial-access-token")))) -}}
{{- $env = append $env (dict "name" "OAUTH_INITIAL_ACCESS_TOKEN_FILE" "value" (printf "%s/initial-access-token" $dir)) -}}
{{- end -}}
{{- end -}}
{{- $env = append $env (dict "name" "OAUTH_ENABLE_CLIENT_ID_METADATA_DOCUMENTS" "value" (printf "%t" $as.clientIDMetadataDocuments.enabled)) -}}
{{- if $as.endpoints.introspection -}}
{{- $env = append $env (dict "name" "OAUTH_ENABLE_INTROSPECTION_ENDPOINT" "value" "true") -}}
{{- end -}}
{{- if $as.endpoints.userinfo -}}
{{- $env = append $env (dict "name" "OAUTH_ENABLE_USERINFO_ENDPOINT" "value" "true") -}}
{{- end -}}
{{- if $as.endpoints.clientConfiguration -}}
{{- $env = append $env (dict "name" "OAUTH_ENABLE_CLIENT_CONFIGURATION_ENDPOINT" "value" "true") -}}
{{- end -}}

{{- $storage := $as.storage -}}
{{- $env = append $env (dict "name" "OAUTH_STORAGE_BACKEND" "value" $storage.type) -}}
{{- if eq $storage.type "valkey" -}}
{{- $env = append $env (dict "name" "OAUTH_VALKEY_ADDR" "value" (required "oauth.authorizationServer.storage.valkey.address is required with storage type valkey" $storage.valkey.address)) -}}
{{- $env = append $env (dict "name" "OAUTH_VALKEY_TLS" "value" (printf "%t" $storage.valkey.tls)) -}}
{{- with $storage.valkey.password.secretKeyRef -}}
{{- if .name -}}
{{- $sources = append $sources (dict "secret" (dict "name" .name "items" (list (dict "key" (required "oauth.authorizationServer.storage.valkey.password.secretKeyRef.key is required with its name" .key) "path" "valkey-password")))) -}}
{{- $env = append $env (dict "name" "OAUTH_VALKEY_PASSWORD_FILE" "value" (printf "%s/valkey-password" $dir)) -}}
{{- end -}}
{{- end -}}
{{- $_ := required "oauth.authorizationServer.storage.encryptionKey.secretKeyRef.name is required with storage type valkey: mcp-oauth stores tokens in Valkey only encrypted" $storage.encryptionKey.secretKeyRef.name -}}
{{- end -}}
{{- with $storage.encryptionKey.secretKeyRef -}}
{{- if .name -}}
{{- $sources = append $sources (dict "secret" (dict "name" .name "items" (list (dict "key" (required "oauth.authorizationServer.storage.encryptionKey.secretKeyRef.key is required with its name" .key) "path" "encryption-key")))) -}}
{{- $env = append $env (dict "name" "OAUTH_ENCRYPTION_KEY_FILE" "value" (printf "%s/encryption-key" $dir)) -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{- toJson (dict "env" $env "sources" $sources) -}}
{{- end -}}
