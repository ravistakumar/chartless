# chartless: build, test, lint the tasks, check them with AnTT and run the control agents. Every Go
# command uses the local toolchain only, so it never downloads one. Go's own per-user build cache is
# used; inside a sandbox that cannot write it, set GOCACHE to a folder of your own (never a shared one
# such as /tmp/gocache).

GO      := GOTOOLCHAIN=local go
BIN     := bin/chartless
# The packages, named so that nothing under work/ (AnTT, its toolchain, scratch files) is built.
PKGS    := ./cmd/... ./internal/...
VERSION := $(shell git describe --always --dirty 2>/dev/null || echo dev)

.PHONY: build test fmt fmt-check vet lint-tasks gen gen-check scan links check setup prepare tasks-check controls demo demo-check clean

build:
	$(GO) build -trimpath -ldflags "-X main.version=$(VERSION)" -o $(BIN) ./cmd/chartless

test:
	$(GO) test $(PKGS)

fmt:
	gofmt -w cmd internal

fmt-check:
	@out="$$(gofmt -l cmd internal)"; if [ -n "$$out" ]; then echo "run make fmt; these files are not gofmt-clean:"; echo "$$out"; exit 1; fi

vet:
	$(GO) vet $(PKGS)

lint-tasks: build
	$(BIN) tasks --lint

gen: build
	$(BIN) report

gen-check: build
	$(BIN) report --check

scan:
	sh scripts/scan.sh

links:
	sh scripts/links.sh

# Needs no AnTT.
check: fmt-check vet test build lint-tasks gen-check scan

# These need AnTT. make setup installs its toolchain, fetches its sources and builds the checker, all in
# work/, then prepares the libraries; it takes minutes the first time.
setup: build
	sh scripts/setup.sh

prepare: build
	$(BIN) prepare

tasks-check: build
	$(BIN) tasks --check

controls: build
	$(BIN) controls

# The demo in examples/demo. demo-check fails when its output differs from the recorded one.
demo: build
	sh examples/demo/run.sh

demo-check: build
	sh scripts/demo-check.sh

# Removes the built program only. work/ holds AnTT and its toolchain, which take minutes to build again.
clean:
	rm -rf bin
