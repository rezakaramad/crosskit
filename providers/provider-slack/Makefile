# Every go command uses go.mod's Go version; golangci-lint cannot typecheck a newer standard library.
GOTOOLCHAIN ?= go$(shell awk '$$1 == "go" { print $$2; exit }' go.mod)
export GOTOOLCHAIN

VERSION ?= v0.0.0-dev
IMAGE   ?= provider-slack-runtime
XPKG    ?= _output/provider-slack.xpkg

GO_LDFLAGS := -X github.com/rezakaramad/crosskit/providers/provider-slack/internal/version.Version=$(VERSION)

.PHONY: all generate build test lint reviewable image xpkg run clean

all: reviewable build

## generate: deepcopy, angryjet methodsets and CRDs (package/crds)
generate:
	go generate -tags generate ./apis/...

## build: provider binary into _output/bin
build:
	CGO_ENABLED=0 go build -ldflags "$(GO_LDFLAGS)" -o _output/bin/provider ./cmd/provider

test:
	go test ./...

lint:
	golangci-lint run ./...

## reviewable: everything CI checks
reviewable: generate lint test

## image: provider runtime image (see Dockerfile)
image:
	docker build . --tag=$(IMAGE) --build-arg VERSION=$(VERSION)

## xpkg: Crossplane package with the runtime image embedded
xpkg: image
	crossplane xpkg build --package-root=package --examples-root=examples --embed-runtime-image=$(IMAGE) -o $(XPKG)

## run: run out-of-cluster against the current kubeconfig (CRDs must be applied)
run:
	go run ./cmd/provider --debug --leader-election=false

clean:
	rm -rf _output
