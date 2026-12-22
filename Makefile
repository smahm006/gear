BINARY := gear
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
BUILD := $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
DATE := $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -X main.version=$(VERSION) -X main.build=$(BUILD) -X main.date=$(DATE)

.PHONY: build test test-integration test-system test-all lint fmt clean

build:
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/$(BINARY) ./cmd/gear

test:
	go vet ./...
	go test -race ./...

test-integration:
	go test -count=1 -tags=integration -race ./...

test-system: build
	GEAR_TEST_BINARY="$(abspath bin/$(BINARY))" go test -count=1 -tags=system ./tests/system/...

# Recipe lines within one rule always run sequentially, in order, one shell
# at a time - this stays L1, then L2, then L3 even under "make -j test-all".
test-all:
	$(MAKE) test
	$(MAKE) test-integration
	$(MAKE) test-system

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
