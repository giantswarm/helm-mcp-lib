##@ Library

# The library chart renders nothing itself: its templates are tested through
# the example charts that depend on it.

.PHONY: helm-test-examples schema-examples

helm-test: helm-test-examples

helm-test-examples: install-helm-unittest ## Run the example charts' unit tests.
	@for c in examples/*/; do \
		[ -d "$$c/tests" ] || continue; \
		helm dependency update "$$c" >/dev/null || exit 1; \
		helm unittest -f 'tests/*_test.yaml' --with-subchart=false "$$c" || exit 1; \
	done

schema-examples: ## Regenerate the example charts' values.schema.json (helm-values-schema-json, schemalint).
	@for c in examples/*/; do \
		(cd "$$c" && helm-values-schema-json --config .schema.yaml && schemalint normalize values.schema.json -o values.schema.json --force) || exit 1; \
	done
