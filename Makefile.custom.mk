##@ Library

# The library chart renders nothing itself: its templates are tested through
# the example charts that depend on it, and through mcp-oauth's loaders.

.PHONY: helm-test-examples roundtrip-test schema-examples

helm-test: helm-test-examples

helm-test-examples: install-helm-unittest ## Run the example charts' unit tests.
	@for c in examples/*/; do \
		[ -d "$$c/tests" ] || continue; \
		helm dependency update "$$c" --skip-refresh >/dev/null || exit 1; \
		helm unittest -f 'tests/*_test.yaml' --with-subchart=false "$$c" || exit 1; \
	done

roundtrip-test: ## Load the example chart's rendered environment with mcp-oauth's oauthconfig.SettingsFromEnv, and check the schema's defaults against the library's.
	cd test && go test -race -count=1 ./...

test: roundtrip-test

schema-examples: ## Regenerate the example charts' values.schema.json (helm-values-schema-json, schemalint).
	@for c in examples/*/; do \
		(cd "$$c" && helm-values-schema-json --config .schema.yaml && schemalint normalize values.schema.json -o values.schema.json --force) || exit 1; \
	done
