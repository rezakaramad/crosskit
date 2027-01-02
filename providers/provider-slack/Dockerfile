# syntax=docker/dockerfile:1

# The GitHub Actions CI job sets this argument for a consistent Go version.
ARG GO_VERSION=1

FROM --platform=${BUILDPLATFORM} golang:${GO_VERSION} AS build

WORKDIR /provider

ENV CGO_ENABLED=0

RUN --mount=target=. --mount=type=cache,target=/go/pkg/mod go mod download

ARG TARGETOS
ARG TARGETARCH
ARG VERSION=v0.0.0-dev

RUN --mount=target=. \
    --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build \
    -ldflags "-X github.com/rezakaramad/crosskit/providers/provider-slack/internal/version.Version=${VERSION}" \
    -o /provider-bin ./cmd/provider

FROM gcr.io/distroless/static-debian12:nonroot AS image
COPY --from=build /provider-bin /usr/local/bin/provider
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/provider"]
