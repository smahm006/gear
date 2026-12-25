BINARY := gear
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
BUILD := $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
DATE := $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -X main.version=$(VERSION) -X main.build=$(BUILD) -X main.date=$(DATE)

# Test controls: V=1 lists every case, RUN selects cases by regular expression
# and SHUFFLE replays a printed seed. $(value) keeps a "$" in RUN literal.
SHUFFLE ?= on
TEST_FLAGS = -shuffle=$(SHUFFLE) $(if $(V),-v) $(if $(value RUN),-run '$(value RUN)')

# Kept outside the source tree and overwritten by each coverage run.
COVER_PROFILE ?= $(or $(TMPDIR),/tmp)/gear-coverage.out

.PHONY: build test test-integration test-system test-all coverage lint fmt clean

build:
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/$(BINARY) ./cmd/gear

test:
	go vet ./...
	go test -race $(TEST_FLAGS) ./...

# Remote suites run from their own directory. Given a package argument, go test
# holds back output until the suite ends unless -v is set.
test-integration:
	go test -C tests/integration -count=1 -tags=integration -race $(TEST_FLAGS)

test-system: build
	GEAR_TEST_BINARY="$(abspath bin/$(BINARY))" go test -C tests/system -count=1 -tags=system $(TEST_FLAGS)

# Keep suites sequential even under make -j.
test-all:
	$(MAKE) test
	$(MAKE) test-integration
	$(MAKE) test-system

# Diagnostic only, with no threshold.
coverage:
	go test -count=1 -coverprofile="$(COVER_PROFILE)" ./...
	go tool cover -func="$(COVER_PROFILE)"

lint:
	go vet ./...
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed on:" && gofmt -l . && exit 1)
	@offenders="$$(grep -rlE '"(gopkg\.in/yaml\.v[0-9]+|go\.yaml\.in/yaml/v[0-9]+)"' --include='*.go' . | grep -v '^\./internal/yamlx/')"; \
	test -z "$$offenders" || (echo "YAML library imported outside internal/yamlx:" && echo "$$offenders" && exit 1)
	@offenders="$$(grep -rl 'os\.Getenv' --include='*.go' . | grep -v '^\./internal/cli/')"; \
	test -z "$$offenders" || (echo "os.Getenv called outside internal/cli:" && echo "$$offenders" && exit 1)

fmt:
	gofmt -w .

clean:
	rm -rf bin/
