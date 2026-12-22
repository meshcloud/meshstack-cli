# Runs on the build platform and cross-compiles for TARGETOS/TARGETARCH, so a
# multi-platform build needs no emulation. buildx sets those two args itself.
#
# go 1.27 (pinned, in lock-step with go.mod and flake.nix). The govulncheck job of
# vulnerabilities.yml runs in this image.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:cf40e1b34de12ac6ed54971f02603801f1ae6071e4cf469d34af8b5f7ac5be3b AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
# .goreleaser.yml and flake.nix set the same ldflag, and all three have to agree. The
# linker ignores an -X whose path does not resolve and warns about nothing, so a stale
# path here is silent.
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build \
      -trimpath \
      -ldflags "-s -w -X github.com/meshcloud/meshstack-cli/cmd/internal.Version=${VERSION}" \
      -o /out/meshstack ./cmd/meshstack

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab

COPY --from=build /out/meshstack /usr/local/bin/meshstack

ENTRYPOINT ["/usr/local/bin/meshstack"]
