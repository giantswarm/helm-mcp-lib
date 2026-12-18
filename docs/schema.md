# Values schema

[`schemas/values.schema.json`](../helm/helm-mcp-lib/schemas/values.schema.json)
describes every value helm-mcp-lib reads, each through its fragment below
[`schemas/`](../helm/helm-mcp-lib/schemas), with the `helm-mcp-lib` key Helm adds
for the dependency. It ships in the chart package, so the version a chart depends
on carries its schema.

A server chart's `values.schema.json` references it at its root and closes the
root with JSON Schema 2020-12's `unevaluatedProperties: false`: the chart's values
are its own keys plus helm-mcp-lib's, and any other key is refused.
`additionalProperties` cannot close such a root, since it does not see the
properties a `$ref` contributes.

```json
{
    "$schema": "https://json-schema.org/draft/2020-12/schema",
    "$ref": "#/$defs/values.schema.json",
    "properties": {
        "upstream": {"type": "string"}
    },
    "unevaluatedProperties": false
}
```

## Generating it

[helm-values-schema-json](https://github.com/losisin/helm-values-schema-json)
takes the reference as `schemaRoot.ref`, bundles it into `$defs`, and with
`noAdditionalProperties` closes a root that has a `$ref` with
`unevaluatedProperties: false`. Leave `schemaRoot.additionalProperties` unset: an
explicit value replaces that.

```yaml
# .schema.yaml
values:
  - values.yaml
draft: 2020
bundle: true
noAdditionalProperties: true
schemaRoot:
  ref: charts/helm-mcp-lib/schemas/values.schema.json
```

The path is inside the library's package, which `helm dependency build` fetches
into `charts/` at the version `Chart.lock` pins; unpack it there before generating
(`tar -xzf charts/helm-mcp-lib-*.tgz -C charts/`), so the schema follows the
dependency's version.

`values.yaml` then names only the chart's own keys, and a library key only to set
a default of the chart's own, marked `hidden` so the library's schema governs it:

```yaml
# -- The server's image repository.
image:  # @schema hidden: true
  repository: giantswarm/model-manager
```

## Validation

Helm 3.18.5 and later, Helm 4, and Flux's helm-controller 1.4 and later (Helm
3.19) validate JSON Schema 2020-12, `unevaluatedProperties` included. Helm 3.18.4
and earlier ignore the keyword: they accept unknown keys instead of refusing them.

## GitHub user authorization

Charts that manage a person's GitHub App grant can reference
[`schemas/githubOAuth.schema.json`](../helm/helm-mcp-lib/schemas/githubOAuth.schema.json)
at `github.oauth`. The library's root schema leaves this integration optional.
Reference only the supported properties when a component implements one flow.

Use `github.oauth.client.id` and `github.oauth.client.secretKeyRef` for direct
GitHub App consent. A component with named GitHub providers also uses
`github.oauth.client.providerName`. Use `github.oauth.tokenExchange` for a
broker that returns a person's existing GitHub grant. Components decide which
flows are available and enforce their prerequisites. GitHub App installation
credentials remain under `github.app`.
