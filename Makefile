SHELL := /usr/bin/env bash
.DEFAULT_GOAL := check

.PHONY: build
build:
	CGO_ENABLED=0 go build -trimpath -o bin/kubetraverse ./cmd/kubetraverse

.PHONY: test
test:
	go test ./...

.PHONY: race
race:
	go test -race ./...

.PHONY: cover
cover:
	go test ./... -coverpkg=./internal/...,./pkg/... -coverprofile=cover.out
	go tool cover -func=cover.out | tail -1

.PHONY: lint
lint:
	test -z "$$(gofmt -l .)"
	go vet ./...
	golangci-lint run ./...

.PHONY: vuln
vuln:
	GOTOOLCHAIN=$$(go env GOVERSION) go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...

FUZZ_TARGETS := \
	fuzz/input/FuzzLoad \
	fuzz/input/FuzzYAMLMatchesKubernetes \
	fuzz/evidence/FuzzSafeText \
	fuzz/assess/FuzzAssess \
	fuzz/packs/FuzzPack \
	fuzz/simulate/FuzzChangeSet

.PHONY: fuzz $(FUZZ_TARGETS)
fuzz: $(FUZZ_TARGETS)

$(FUZZ_TARGETS): fuzz/%:
	go test ./internal/$(*D) -run '^$$' -fuzz '^$(*F)$$' -fuzztime $${FUZZTIME:-30s}

.PHONY: docs
docs:
	go run ./hack/ruledocs > docs/rules.md
	go run ./hack/licenses > THIRD_PARTY_LICENSES.txt

.PHONY: generated
generated: docs
	git diff --exit-code -- docs/rules.md THIRD_PARTY_LICENSES.txt

.PHONY: golden
golden:
	go test ./internal/report -update

.PHONY: demo
demo: build
	KUBETRAVERSE=bin/kubetraverse examples/demo/run.sh

.PHONY: examples
examples: build
	examples/render.sh

.PHONY: offline
offline:
	integration/offline.sh

.PHONY: integration-kind integration-k3s integration-k0s
integration-kind integration-k3s integration-k0s: integration-%:
	integration/cluster.sh up $*
	status=0; integration/cluster.sh test $* || status=$$?; integration/cluster.sh down $*; exit $$status

.PHONY: bench
bench:
	hack/bench/run.sh

.PHONY: snapshot-release
snapshot-release:
	goreleaser release --snapshot --clean --skip=sign

.PHONY: check
check: lint test build
