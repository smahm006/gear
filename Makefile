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

# The approved test support files and suite entry points that lint accepts.
# Adding to either list needs owner approval.
TEST_SUPPORT := \
	cmd/gear/helpers_test.go \
	$(addprefix examples/,doubles_test.go fixtures_test.go helpers_test.go) \
	$(addprefix internal/connection/,doubles_test.go fixtures_test.go helpers_test.go) \
	$(addprefix internal/engine/,doubles_test.go fixtures_test.go helpers_test.go) \
	internal/events/doubles_test.go \
	internal/events/render/helpers_test.go \
	$(addprefix internal/expression/,doubles_test.go fixtures_test.go) \
	internal/inventory/fixtures_test.go \
	$(addprefix internal/playbook/,doubles_test.go fixtures_test.go helpers_test.go) \
	internal/roles/fixtures_test.go \
	$(addprefix internal/tasks/,doubles_test.go fixtures_test.go helpers_test.go) \
	$(addprefix internal/tasks/modules/,doubles_test.go fixtures_test.go helpers_test.go) \
	internal/templatex/helpers_test.go \
	internal/variables/fixtures_test.go \
	$(addprefix tests/integration/,doubles_test.go fixtures_test.go helpers_test.go) \
	$(addprefix tests/system/,fixtures_test.go helpers_test.go)
TEST_MAINS := cmd/gear/main_test.go tests/integration/main_test.go tests/system/main_test.go

# Data trees shared by several test functions, exempt from data naming.
SHARED_TESTDATA := tests/system/testdata/deployment/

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
	@offenders="$$(find . \( -name '.?*' -o -name node_modules -o -path ./docs -o -path ./bin \) -prune -o -type f -print | sed 's|^\./||' | sort | while IFS= read -r f; do \
		case "$${f##*/}" in \
		*helper*_test.go|*fixture*_test.go|*double*_test.go|*mock*_test.go|*fake*_test.go|*stub*_test.go|*spy*_test.go|*spies*_test.go|*util*_test.go|*support*_test.go) \
			case " $(TEST_SUPPORT) " in *" $$f "*) ;; *) echo "$$f: not an approved test support file";; esac;; \
		esac; \
		case "$$f" in *_test.go) \
			case " $(TEST_MAINS) " in *" $$f "*) ;; *) ! grep -q '^func TestMain(' "$$f" || echo "$$f: TestMain outside the approved suite entry points";; esac;; \
		esac; \
		case "$$f" in testdata/*|*/testdata/*) ;; *) continue;; esac; \
		for shared in $(SHARED_TESTDATA); do case "$$f" in "$$shared"*) continue 2;; esac; done; \
		pkg=$${f%%testdata/*}; rest=$${f#*testdata/}; input=$${rest#*/}; top=$${input%%/*}; \
		if [ "$$input" = "$$rest" ]; then echo "$$f: test data must sit in testdata/<feature>/"; continue; fi; \
		stem=$${top%.*}; \
		funcs="$$(sed -n 's/^func \(Test[A-Za-z0-9_]*\)(.*/\1/p' "$${pkg:-./}"*_test.go 2>/dev/null | tr '[:upper:]' '[:lower:]')"; \
		{ printf '%s\n' "$$stem" | grep -Eqx 'test(_[a-z0-9]+)+' && \
			printf '%s\n' "$$funcs" | grep -qx "$$(printf '%s' "$$stem" | tr -d _)"; } || \
			echo "$$f: data name $$stem does not match a test function in the package"; \
		case_path=$$input; \
		if [ "$$top" != "$$input" ]; then \
			case_path=$${input#*/}; case_name=$${case_path%%/*}; \
			[ "$$case_name" != "$$case_path" ] || case_name=$${case_name%.*}; \
			printf '%s\n' "$$case_name" | grep -Eqx '[a-z0-9]+(_[a-z0-9]+){0,2}' || \
				echo "$$f: case stem $$case_name must be at most three lowercase words"; \
		fi; \
		case "$$case_path" in */*) ;; *.yml) echo "$$f: YAML test input must use .yaml";; esac; \
	done)"; \
	test -z "$$offenders" || (echo "Test naming rules broken:" && echo "$$offenders" && exit 1)
	@imports="$$(go list -tags=integration,system -f '{{$$dir := .Dir}}{{range .Imports}}code {{.}} {{$$dir}}{{"\n"}}{{end}}{{range .TestImports}}test {{.}} {{$$dir}}{{"\n"}}{{end}}{{range .XTestImports}}test {{.}} {{$$dir}}{{"\n"}}{{end}}' ./...)" && \
	module="$$(go list -m)" && \
	offenders="$$(echo "$$imports" | awk -v tests="$$module/tests/" -v own="$$module/" ' \
		$$1 == "code" { used[$$2] = 1; if ($$2 ~ /^testing($$|\/)|^net\/http\/httptest$$/ || index($$2, tests) == 1) print } \
		$$1 == "test" && $$2 ~ /^[^\/]*\./ && index($$2, own) != 1 { seen[$$0] = 1 } \
		END { for (line in seen) { split(line, field); if (!(field[2] in used)) print line } }' | sort | \
	while read -r kind import dir; do \
		for f in "$$dir"/*.go; do \
			case "$$f" in *_test.go) found=test;; *) found=code;; esac; \
			[ "$$found" = "$$kind" ] && grep -q "\"$$import\"" "$$f" || continue; \
			case "$$kind" in \
			code) echo "$${f#$(CURDIR)/}: production code imports test code $$import";; \
			test) echo "$${f#$(CURDIR)/}: test-only dependency $$import needs owner approval";; \
			esac; \
		done; \
	done)" && \
	{ test -z "$$offenders" || { echo "Test dependency rules broken:" && echo "$$offenders" && exit 1; }; }

fmt:
	gofmt -w .

clean:
	rm -rf bin/
