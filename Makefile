BINARY := gear
VERSION = $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
BUILD = $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
DATE = $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS = -X main.version=$(VERSION) -X main.build=$(BUILD) -X main.date=$(DATE)

# Test controls: V=1 lists every case, RUN selects cases by regular expression
# and SHUFFLE replays a printed seed. $(value) keeps a "$" in RUN literal.
SHUFFLE ?= on
TEST_FLAGS = -shuffle=$(SHUFFLE) $(if $(V),-v) $(if $(value RUN),-run '$(value RUN)')

# Kept outside the source tree and overwritten by each coverage run.
COVER_PROFILE ?= $(or $(TMPDIR),/tmp)/gear-coverage.out

.PHONY: help build clean test test-unit test-integration test-system coverage lint fmt

define HELP
Usage: make <target>

Build
  build             Build the static CLI in bin/
  clean             Remove bin/

Tests
  test              Run all three suites in order
  test-unit         Run vet and local tests with race detection
  test-integration  Run SSH tests with Docker
  test-system       Run CLI tests with Vagrant and libvirt
  coverage          Report local test coverage

Code quality
  lint              Check Go code and repository conventions
  fmt               Format Go source files
endef

help:
	$(info $(HELP))
	@:

build:
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/$(BINARY) ./cmd/gear

test-unit:
	go vet ./...
	go test -race $(TEST_FLAGS) ./...

# Remote suites run from their own directory. Given a package argument, go test
# holds back output until the suite ends unless -v is set.
test-integration:
	go test -C tests/integration -count=1 -tags=integration -race $(TEST_FLAGS)

test-system: build
	GEAR_TEST_BINARY="$(abspath bin/$(BINARY))" go test -C tests/system -count=1 -tags=system $(TEST_FLAGS)

# Keep suites sequential even under make -j.
test:
	$(MAKE) test-unit
	$(MAKE) test-integration
	$(MAKE) test-system

# Measure Gear and its examples independently of developer tools.
coverage:
	go test -count=1 -coverprofile="$(COVER_PROFILE)" ./cmd/... ./internal/... ./examples/...
	go tool cover -func="$(COVER_PROFILE)"

lint:
	go vet ./...
	go run ./tools/lint

fmt:
	gofmt -w .

clean:
	rm -rf bin/
