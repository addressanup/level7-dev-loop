SHELL := /bin/sh

override PROJECT_ROOT := $(abspath $(dir $(lastword $(MAKEFILE_LIST))))
GO_VERSION ?= $(shell sed -n '1p' "$(PROJECT_ROOT)/.go-version")
override GO_ROOT := $(PROJECT_ROOT)/.cache/toolchains/go$(GO_VERSION)
override GO := $(GO_ROOT)/bin/go
override GOFMT := $(GO_ROOT)/bin/gofmt
override TELEMETRY_DIR := $(PROJECT_ROOT)/.cache/go/telemetry

override UNAME_S := $(shell uname -s)
override UNAME_M := $(shell uname -m)
ifeq ($(UNAME_S),Darwin)
override HOST_GOOS := darwin
else ifeq ($(UNAME_S),Linux)
override HOST_GOOS := linux
else
$(error unsupported harness operating system: $(UNAME_S))
endif
ifneq ($(filter arm64 aarch64,$(UNAME_M)),)
override HOST_GOARCH := arm64
else ifneq ($(filter x86_64 amd64,$(UNAME_M)),)
override HOST_GOARCH := amd64
else
$(error unsupported harness architecture: $(UNAME_M))
endif

override L7_EXPECT_GO_VERSION := go$(GO_VERSION)
override L7_LOG_FORMAT := json
override L7_LOG_LEVEL := INFO
override L7_TELEMETRY := off
override L7_NETWORK := off
override CORE_MODULE_PATH := $(strip $(shell awk -F '\t' '$$1 == "core" && $$2 == "active" { print $$4 }' "$(PROJECT_ROOT)/harness/modules.lock.tsv"))
ifneq ($(words $(CORE_MODULE_PATH)),1)
$(error harness/modules.lock.tsv must contain exactly one active core module)
endif
override HARNESS_IMPORT_PATH := $(CORE_MODULE_PATH)/internal/harness
override HARNESS_IDENTITY_LDFLAGS := -X $(HARNESS_IMPORT_PATH).expectedGoVersion=$(L7_EXPECT_GO_VERSION) -X $(HARNESS_IMPORT_PATH).expectedGOOS=$(HOST_GOOS) -X $(HARNESS_IMPORT_PATH).expectedGOARCH=$(HOST_GOARCH)
ifneq ($(filter environment environment override,$(origin L7_CLI_VERSION)),)
$(error L7_CLI_VERSION must be an explicit make command-line variable, not ambient environment state)
endif
ifneq ($(filter environment environment override,$(origin L7_PACKAGE_CHANNEL)),)
$(error L7_PACKAGE_CHANNEL must be an explicit make command-line variable, not ambient environment state)
endif
ifneq ($(filter environment environment override,$(origin OUTCOME_EVAL_CONFIRM) $(origin OUTCOME_EVAL_ARGS)),)
$(error OUTCOME_EVAL_CONFIRM and OUTCOME_EVAL_ARGS must be explicit make command-line variables, not ambient environment state)
endif
L7_CLI_VERSION ?= 1.0.0-dev
L7_PACKAGE_CHANNEL ?= development-candidate
override CLI_PACKAGE := ./cmd/l7
override CLI_LDFLAGS := -buildid= -X main.version=$(L7_CLI_VERSION)

override GOENV := off
override GOTOOLCHAIN := local
override GOWORK := off
override GO111MODULE := on
override GOFLAGS := -tags=grammar_subset,grammar_subset_javascript,grammar_subset_typescript,grammar_subset_tsx,grammar_subset_python
override GOROOT := $(GO_ROOT)
override CGO_ENABLED := 0
override GOOS := $(HOST_GOOS)
override GOARCH := $(HOST_GOARCH)
override GOEXPERIMENT :=
override GOFIPS140 := off
ifeq ($(HOST_GOARCH),amd64)
override GOAMD64 := v1
else ifeq ($(HOST_GOARCH),arm64)
override GOARM64 := v8.0
endif
override GOPATH := $(PROJECT_ROOT)/.cache/go/path
override GOBIN := $(PROJECT_ROOT)/.cache/go/bin
override GOCACHE := $(PROJECT_ROOT)/.cache/go/build
override GOMODCACHE := $(PROJECT_ROOT)/.cache/go/mod
override GOTMPDIR := $(PROJECT_ROOT)/.cache/go/tmp
override TMPDIR := $(GOTMPDIR)
override GOPROXY := off
override GOSUMDB := off
override GOPRIVATE :=
override GONOPROXY :=
override GONOSUMDB :=
override GOINSECURE :=
override GOVCS := *:off
override GOAUTH := off
override TEST_TELEMETRY_DIR := $(TELEMETRY_DIR)
override GIT_TERMINAL_PROMPT := 0
override LC_ALL := C
override TZ := UTC

export GOENV GOTOOLCHAIN GOWORK GO111MODULE GOFLAGS GOROOT CGO_ENABLED GOOS GOARCH GOEXPERIMENT GOFIPS140
export GOAMD64 GOARM64 GOPATH GOBIN GOCACHE GOMODCACHE GOTMPDIR TMPDIR GOPROXY GOSUMDB GOPRIVATE GONOPROXY
export GONOSUMDB GOINSECURE GOVCS GOAUTH TEST_TELEMETRY_DIR GIT_TERMINAL_PROMPT LC_ALL TZ
export L7_EXPECT_GO_VERSION L7_LOG_FORMAT L7_LOG_LEVEL L7_TELEMETRY L7_NETWORK

.PHONY: bootstrap bootstrap-ci bootstrap-go-check bootstrap-modules-check prepare toolchain-check install build cli-build cli-cross-build v1-inputs v1-package v1-package-check v1-candidate v1-conformance-check v1-candidate-check cli-benchmark-check outcome-eval outcome-eval-smoke cli-actual-host-compile distribution distribution-check stable-release-preflight-check l7-bootstrap-check build-control-check policy-check ready-check l7-import-closure-check import-check candidate-check format-check technical-lint lint typecheck test race-check fuzz-check reproducible cli-reproducible technical-verify verify ci

bootstrap:
	@./scripts/harness/bootstrap-go.sh "$(GO_VERSION)"

bootstrap-ci: bootstrap
	@"$(PROJECT_ROOT)/scripts/harness/prepare-cache.sh" "$(PROJECT_ROOT)" "$(GO_VERSION)"
	@"$(PROJECT_ROOT)/scripts/harness/bootstrap-modules.sh" "$(GO)" "$(GO_VERSION)"

bootstrap-go-check: prepare
	@./scripts/harness/check-bootstrap-go.sh

bootstrap-modules-check:
	@./scripts/harness/check-bootstrap-modules.sh

prepare:
	@"$(PROJECT_ROOT)/scripts/harness/prepare-cache.sh" "$(PROJECT_ROOT)" "$(GO_VERSION)"

toolchain-check: prepare
	@test -x "$(GO)" || { echo "missing pinned Go $(GO_VERSION); run: make bootstrap GO_VERSION=$(GO_VERSION)" >&2; exit 1; }
	@test "$$("$(GO)" env GOVERSION)" = "$(L7_EXPECT_GO_VERSION)"
	@test "$$("$(GO)" env GOROOT)" = "$(GO_ROOT)"
	@test "$$("$(GO)" env GOTOOLDIR)" = "$(GO_ROOT)/pkg/tool/$(HOST_GOOS)_$(HOST_GOARCH)"
	@test "$$("$(GO)" env GOOS)" = "$(HOST_GOOS)"
	@test "$$("$(GO)" env GOARCH)" = "$(HOST_GOARCH)"
	@test "$$("$(GO)" env GOHOSTOS)" = "$(HOST_GOOS)"
	@test "$$("$(GO)" env GOHOSTARCH)" = "$(HOST_GOARCH)"
	@test "$$("$(GO)" env GOTOOLCHAIN)" = "local"
	@test "$$("$(GO)" env GOWORK)" = "off"
	@test "$$("$(GO)" env GOFLAGS)" = "$(GOFLAGS)"
	@test "$$("$(GO)" env CGO_ENABLED)" = "0"
	@test "$$("$(GO)" env GOPROXY)" = "off"
	@test "$$("$(GO)" env GOSUMDB)" = "off"
	@test "$$("$(GO)" env GOVCS)" = "*:off"
	@test "$$("$(GO)" env GOAUTH)" = "off"
	@test -z "$$("$(GO)" env GOEXPERIMENT)"
	@test "$$("$(GO)" env GOFIPS140)" = "off"
	@test "$$("$(GO)" env GOTELEMETRY)" = "off"
	@test "$$("$(GO)" env GOTELEMETRYDIR)" = "$(TELEMETRY_DIR)"
	@test "$$("$(GO)" env GOCACHE)" = "$(GOCACHE)"
	@test "$$("$(GO)" env GOMODCACHE)" = "$(GOMODCACHE)"
	@test "$$("$(GO)" env GOPATH)" = "$(GOPATH)"
	@test "$$("$(GO)" env GOTMPDIR)" = "$(GOTMPDIR)"
	@test "$$TMPDIR" = "$(GOTMPDIR)"
	@grep -Fq 'TEST_TELEMETRY_DIR' "$(GO_ROOT)/src/cmd/internal/telemetry/telemetry.go"
	@grep -Fq 'TEST_TELEMETRY_DIR' "$(GO_ROOT)/src/cmd/internal/telemetry/counter/counter.go"

# Production dependencies are exact-version pinned and verified before build;
# Tree-sitter compilation embeds only the four declared v1 grammar blobs.
install: toolchain-check
	@"$(GO)" mod download
	@"$(GO)" mod verify
	@"$(GO)" mod tidy -diff

build: cli-build

cli-build: install
	@mkdir -p "$(PROJECT_ROOT)/build/bin"
	@"$(GO)" build -mod=readonly -trimpath -buildvcs=false -ldflags='$(CLI_LDFLAGS)' -o "$(PROJECT_ROOT)/build/bin/l7" $(CLI_PACKAGE)

cli-cross-build: install
	@mkdir -p "$(PROJECT_ROOT)/build/bin"
	@GOOS=darwin GOARCH=arm64 GOARM64=v8.0 "$(GO)" build -mod=readonly -trimpath -buildvcs=false -ldflags='$(CLI_LDFLAGS)' -o "$(PROJECT_ROOT)/build/bin/l7-darwin-arm64" $(CLI_PACKAGE)
	@GOOS=darwin GOARCH=amd64 GOAMD64=v1 "$(GO)" build -mod=readonly -trimpath -buildvcs=false -ldflags='$(CLI_LDFLAGS)' -o "$(PROJECT_ROOT)/build/bin/l7-darwin-amd64" $(CLI_PACKAGE)
	@GOOS=linux GOARCH=arm64 GOARM64=v8.0 "$(GO)" build -mod=readonly -trimpath -buildvcs=false -ldflags='$(CLI_LDFLAGS)' -o "$(PROJECT_ROOT)/build/bin/l7-linux-arm64" $(CLI_PACKAGE)
	@GOOS=linux GOARCH=amd64 GOAMD64=v1 "$(GO)" build -mod=readonly -trimpath -buildvcs=false -ldflags='$(CLI_LDFLAGS)' -o "$(PROJECT_ROOT)/build/bin/l7-linux-amd64" $(CLI_PACKAGE)

v1-inputs: install
	@mkdir -p "$(PROJECT_ROOT)/build/v1-inputs/darwin-arm64" "$(PROJECT_ROOT)/build/v1-inputs/darwin-amd64"
	@GOOS=darwin GOARCH=arm64 GOARM64=v8.0 "$(GO)" build -mod=readonly -trimpath -buildvcs=false -ldflags='$(CLI_LDFLAGS)' -o "$(PROJECT_ROOT)/build/v1-inputs/darwin-arm64/l7" $(CLI_PACKAGE)
	@GOOS=darwin GOARCH=amd64 GOAMD64=v1 "$(GO)" build -mod=readonly -trimpath -buildvcs=false -ldflags='$(CLI_LDFLAGS)' -o "$(PROJECT_ROOT)/build/v1-inputs/darwin-amd64/l7" $(CLI_PACKAGE)
	@xcrun swiftc -O -target arm64-apple-macos13.0 -o "$(PROJECT_ROOT)/build/v1-inputs/darwin-arm64/l7-embed" "$(PROJECT_ROOT)/cmd/l7-embed/main.swift"
	@xcrun swiftc -O -target x86_64-apple-macos13.0 -o "$(PROJECT_ROOT)/build/v1-inputs/darwin-amd64/l7-embed" "$(PROJECT_ROOT)/cmd/l7-embed/main.swift"

v1-package: install
	@mkdir -p "$(PROJECT_ROOT)/build/v1-candidate"
	@"$(GO)" run -mod=readonly ./cmd/l7pack --root "$(PROJECT_ROOT)" --input "$(PROJECT_ROOT)/build/v1-inputs" --output "$(PROJECT_ROOT)/build/v1-candidate" --version "$(L7_CLI_VERSION)" --channel "$(L7_PACKAGE_CHANNEL)"

v1-package-check: install
	@set -eu; \
	 work="$$(mktemp -d "$(PROJECT_ROOT)/build/v1-package-check.XXXXXX")"; \
	 cleanup() { case $$work in "$(PROJECT_ROOT)"/build/v1-package-check.*) rm -rf -- "$$work" ;; *) return 1 ;; esac; }; \
	 trap cleanup EXIT; \
	 trap 'exit 130' HUP INT TERM; \
	 "$(GO)" run -mod=readonly ./internal/harness/v1candidate \
	   --candidate "$(PROJECT_ROOT)/build/v1-candidate" \
	   --stable "$(PROJECT_ROOT)/build/distributions" \
	   --work "$$work" \
	   --candidate-version "$(L7_CLI_VERSION)" \
	   --candidate-channel "$(L7_PACKAGE_CHANNEL)"; \
	 test -z "$$(find "$$work" -mindepth 1 -print -quit)"

v1-candidate: v1-inputs v1-package

v1-conformance-check: v1-candidate
	@set -eu; \
	 test "$$(git -C "$(PROJECT_ROOT)" rev-parse --show-toplevel)" = "$(PROJECT_ROOT)"; \
	 state="$$(git -C "$(PROJECT_ROOT)" status --porcelain --untracked-files=all)"; \
	 test -z "$$state" || { echo 'v1-conformance-check: exact-head checkout must be clean' >&2; exit 1; }; \
	 if test "$(L7_PACKAGE_CHANNEL)" = stable; then \
	   $(MAKE) -C "$(PROJECT_ROOT)" distribution v1-package-check GO_VERSION="$(GO_VERSION)" \
	     L7_CLI_VERSION="$(L7_CLI_VERSION)" L7_PACKAGE_CHANNEL="$(L7_PACKAGE_CHANNEL)"; \
	 else \
	   ./scripts/harness/check-v1-conformance.sh "$(GO)"; \
	 fi

v1-candidate-check: v1-candidate v1-conformance-check
	@set -eu; \
	 second="$$(mktemp -d "$(PROJECT_ROOT)/build/v1-repro.XXXXXX")"; \
	 trap 'rm -rf "$$second"' EXIT HUP INT TERM; \
	 mkdir -p "$$second/input/darwin-arm64" "$$second/input/darwin-amd64" "$$second/output"; \
	 GOOS=darwin GOARCH=arm64 GOARM64=v8.0 "$(GO)" build -mod=readonly -trimpath -buildvcs=false -ldflags='$(CLI_LDFLAGS)' -o "$$second/input/darwin-arm64/l7" $(CLI_PACKAGE); \
	 GOOS=darwin GOARCH=amd64 GOAMD64=v1 "$(GO)" build -mod=readonly -trimpath -buildvcs=false -ldflags='$(CLI_LDFLAGS)' -o "$$second/input/darwin-amd64/l7" $(CLI_PACKAGE); \
	 xcrun swiftc -O -target arm64-apple-macos13.0 -o "$$second/input/darwin-arm64/l7-embed" "$(PROJECT_ROOT)/cmd/l7-embed/main.swift"; \
	 xcrun swiftc -O -target x86_64-apple-macos13.0 -o "$$second/input/darwin-amd64/l7-embed" "$(PROJECT_ROOT)/cmd/l7-embed/main.swift"; \
	 cmp "$(PROJECT_ROOT)/build/v1-inputs/darwin-arm64/l7" "$$second/input/darwin-arm64/l7"; \
	 cmp "$(PROJECT_ROOT)/build/v1-inputs/darwin-amd64/l7" "$$second/input/darwin-amd64/l7"; \
	 cmp "$(PROJECT_ROOT)/build/v1-inputs/darwin-arm64/l7-embed" "$$second/input/darwin-arm64/l7-embed"; \
	 cmp "$(PROJECT_ROOT)/build/v1-inputs/darwin-amd64/l7-embed" "$$second/input/darwin-amd64/l7-embed"; \
	 "$(GO)" run -mod=readonly ./cmd/l7pack --root "$(PROJECT_ROOT)" --input "$$second/input" --output "$$second/output" --version "$(L7_CLI_VERSION)" --channel "$(L7_PACKAGE_CHANNEL)" >/dev/null; \
	 cmp "$(PROJECT_ROOT)/build/v1-candidate/level7-dev-loop-$(L7_CLI_VERSION)-codex.zip" "$$second/output/level7-dev-loop-$(L7_CLI_VERSION)-codex.zip"; \
	 cmp "$(PROJECT_ROOT)/build/v1-candidate/level7-dev-loop-$(L7_CLI_VERSION)-claude.zip" "$$second/output/level7-dev-loop-$(L7_CLI_VERSION)-claude.zip"; \
	 printf 'v1-candidate-check: PASS (darwin arm64/amd64 reproducible binaries and host packages; unsigned release blocked)\n'

cli-benchmark-check: toolchain-check
	@test -n "$(L7_BENCHMARK_BASE_ROOT)" || { echo 'L7_BENCHMARK_BASE_ROOT must name a separate base checkout' >&2; exit 1; }
	@./scripts/harness/check-cli-benchmarks.sh "$(GO)" "$(L7_BENCHMARK_BASE_ROOT)" "$(PROJECT_ROOT)"

outcome-eval: cli-build
	@"$(GO)" run -mod=readonly ./internal/harness/outcomeeval run --l7 "$(PROJECT_ROOT)/build/bin/l7" --out "$(PROJECT_ROOT)/.cache/outcome-eval" $(if $(filter 1,$(OUTCOME_EVAL_CONFIRM)),--confirm) $(OUTCOME_EVAL_ARGS)

outcome-eval-smoke: cli-build
	@"$(GO)" run -mod=readonly ./internal/harness/outcomeeval run --smoke --l7 "$(PROJECT_ROOT)/build/bin/l7" --out "$(PROJECT_ROOT)/.cache/outcome-eval"

distribution: install
	@"$(GO)" run -mod=readonly ./internal/harness/distribution --root "$(PROJECT_ROOT)" --output "$(PROJECT_ROOT)/build/distributions"

distribution-check: install
	@./scripts/harness/check-distribution.sh "$(GO)"

stable-release-preflight-check:
	@sh "$(PROJECT_ROOT)/scripts/harness/check-stable-release-preflight.sh"

# The user-facing bootstrap is exercised offline against fake curl/gh fixtures.
l7-bootstrap-check:
	@sh "$(PROJECT_ROOT)/scripts/harness/check-l7-bootstrap.sh"

build-control-check: toolchain-check
	@"$(GO)" run -mod=readonly ./internal/harness/buildcontrol

policy-check: build-control-check

ready-check: toolchain-check
	@"$(GO)" run -mod=readonly ./internal/harness/buildcontrol --require-ready

l7-import-closure-check: toolchain-check
	@set -eu; \
	 validate_imports() { \
	   label=$$1; \
	   imports=$$2; \
	   allowed=$$3; \
	   for imported in $$imports; do \
	     accepted=false; \
	     for allowed_import in $$allowed; do \
	       if test "$$imported" = "$$allowed_import"; then accepted=true; break; fi; \
	     done; \
	     if test "$$accepted" != true; then \
	       printf 'l7-import-closure-check: %s imports non-allowlisted %s\n' "$$label" "$$imported" >&2; \
	       return 1; \
	     fi; \
	   done; \
	 }; \
	 domain_allowed='strings'; \
	 app_allowed='context $(CORE_MODULE_PATH)/internal/l7/domain strings unicode/utf8'; \
	 presentation_allowed='bytes encoding/json fmt $(CORE_MODULE_PATH)/internal/l7/domain strconv'; \
	 for target in '$(HOST_GOOS)/$(HOST_GOARCH)' 'darwin/arm64' 'darwin/amd64' 'linux/arm64' 'linux/amd64'; do \
	   goos=$${target%/*}; \
	   goarch=$${target#*/}; \
	   domain_imports=$$(GOOS="$$goos" GOARCH="$$goarch" GOARM64=v8.0 GOAMD64=v1 "$(GO)" list -mod=readonly -f '{{join .Imports " "}}' ./internal/l7/domain); \
	   app_imports=$$(GOOS="$$goos" GOARCH="$$goarch" GOARM64=v8.0 GOAMD64=v1 "$(GO)" list -mod=readonly -f '{{join .Imports " "}}' ./internal/l7/app); \
	   presentation_imports=$$(GOOS="$$goos" GOARCH="$$goarch" GOARM64=v8.0 GOAMD64=v1 "$(GO)" list -mod=readonly -f '{{join .Imports " "}}' ./internal/l7/presentation); \
	   validate_imports "internal/l7/domain ($$target)" "$$domain_imports" "$$domain_allowed"; \
	   validate_imports "internal/l7/app ($$target)" "$$app_imports" "$$app_allowed"; \
	   validate_imports "internal/l7/presentation ($$target)" "$$presentation_imports" "$$presentation_allowed"; \
	 done; \
	 if validate_imports 'non-domain repository probe' "$$app_allowed $(CORE_MODULE_PATH)/internal/evaluator" "$$app_allowed" >/dev/null 2>&1; then \
	   printf 'l7-import-closure-check: accepted non-domain repository probe\n' >&2; \
	   exit 1; \
	 fi; \
	 if validate_imports 'indirect filesystem probe' "$$app_allowed io/ioutil" "$$app_allowed" >/dev/null 2>&1; then \
	   printf 'l7-import-closure-check: accepted indirect filesystem probe\n' >&2; \
	   exit 1; \
	 fi; \
	 printf 'l7-import-closure-check: PASS (3 package closures; host plus darwin/linux arm64 and amd64; 2 negative probes)\n'

import-check: toolchain-check l7-import-closure-check
	@./scripts/harness/check-import-boundaries.sh "$(GO)"

candidate-check: policy-check import-check

format-check: toolchain-check
	@unformatted="$$(find . -type f -name '*.go' -not -path './.cache/*' -not -path './build/*' -print0 | xargs -0 "$(GOFMT)" -l)"; \
	 test -z "$$unformatted" || { printf 'unformatted Go files:\n%s\n' "$$unformatted" >&2; exit 1; }

technical-lint: install import-check format-check bootstrap-go-check bootstrap-modules-check
	@for script in scripts/harness/*.sh; do sh -n "$$script"; done
	@"$(GO)" vet -mod=readonly ./...

lint: policy-check technical-lint

typecheck: install
	@"$(GO)" test -mod=readonly -trimpath -buildvcs=false -ldflags='$(HARNESS_IDENTITY_LDFLAGS)' -run '^$$' -count=1 ./...

cli-actual-host-compile: install
	@"$(GO)" test -mod=readonly -trimpath -buildvcs=false -tags l7_actual_provider -run '^$$' -count=1 ./...

test: install
	@"$(GO)" test -mod=readonly -trimpath -buildvcs=false -ldflags='$(HARNESS_IDENTITY_LDFLAGS)' -count=1 -shuffle=off -timeout=2m ./...

race-check: install
	@CGO_ENABLED=1 "$(GO)" test -mod=readonly -trimpath -buildvcs=false -race -p=1 -count=1 -shuffle=off -timeout=5m ./internal/l7/... ./cmd/l7 ./cmd/l7pack ./internal/harness/v1candidate

fuzz-check: install
	@./scripts/harness/check-l7-fuzz.sh "$(GO)"

reproducible: install
	@set -eu; \
	 repro_root="$$(mktemp -d "$(PROJECT_ROOT)/.cache/repro/go$(GO_VERSION).XXXXXX")"; \
	 mkdir "$$repro_root/a-cache" "$$repro_root/b-cache"; \
	 GOCACHE="$$repro_root/a-cache" "$(GO)" test -mod=readonly -c -trimpath -buildvcs=false -ldflags='-buildid= $(HARNESS_IDENTITY_LDFLAGS)' -o "$$repro_root/harness-a.test" ./internal/harness; \
	 GOCACHE="$$repro_root/b-cache" "$(GO)" test -mod=readonly -c -trimpath -buildvcs=false -ldflags='-buildid= $(HARNESS_IDENTITY_LDFLAGS)' -o "$$repro_root/harness-b.test" ./internal/harness; \
	 cmp "$$repro_root/harness-a.test" "$$repro_root/harness-b.test"; \
	 if command -v sha256sum >/dev/null 2>&1; then sha256sum "$$repro_root/harness-a.test"; else shasum -a 256 "$$repro_root/harness-a.test"; fi

cli-reproducible: install
	@set -eu; \
	 repro_root="$$(mktemp -d "$(PROJECT_ROOT)/.cache/repro/cli-go$(GO_VERSION).XXXXXX")"; \
	 mkdir "$$repro_root/a-cache" "$$repro_root/b-cache"; \
	 GOCACHE="$$repro_root/a-cache" "$(GO)" build -mod=readonly -trimpath -buildvcs=false -ldflags='$(CLI_LDFLAGS)' -o "$$repro_root/l7-a" $(CLI_PACKAGE); \
	 GOCACHE="$$repro_root/b-cache" "$(GO)" build -mod=readonly -trimpath -buildvcs=false -ldflags='$(CLI_LDFLAGS)' -o "$$repro_root/l7-b" $(CLI_PACKAGE); \
	 cmp "$$repro_root/l7-a" "$$repro_root/l7-b"; \
	 if command -v sha256sum >/dev/null 2>&1; then sha256sum "$$repro_root/l7-a"; else shasum -a 256 "$$repro_root/l7-a"; fi

technical-verify: install technical-lint typecheck cli-actual-host-compile test race-check fuzz-check reproducible cli-reproducible distribution-check stable-release-preflight-check l7-bootstrap-check

verify: policy-check technical-verify

ci: technical-verify
