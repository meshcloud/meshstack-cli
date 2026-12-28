# Runs on the build platform and cross-compiles for TARGETOS/TARGETARCH, so a
# multi-platform build needs no emulation. buildx sets those two args itself.
#
# go 1.27 (pinned, in lock-step with go.mod and flake.nix).
FROM --platform=$BUILDPLATFORM golang:1.27-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build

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
