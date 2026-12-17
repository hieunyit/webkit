# syntax=docker/dockerfile:1.7
#
# Base images are pinned to tag@sha256 (multi-arch index digest) so a rebuild is reproducible and a retagged
# upstream image cannot slip in (SEC-16/SEC-24). To update one, pick the tag and read its current index digest:
#   docker buildx imagetools inspect node:24-alpine | grep -m1 Digest
# (or `docker pull <tag> && docker inspect --format '{{index .RepoDigests 0}}' <tag>`), replace the digest below,
# rebuild (`docker build -f deploy/Dockerfile .`) and let CI's Trivy scan pass. Dependabot (.github/dependabot.yml,
# ecosystem "docker", directory /deploy) proposes these digest bumps automatically.

# Stage 1: Build React SPA
FROM public.ecr.aws/docker/library/node:24-alpine@sha256:deb5d6677935319519001805859a80efb24b45a7e9e291f574809f3b938eba6f AS web-builder
WORKDIR /src/web
COPY web/ ./
# Plugin frontends are npm workspaces (../plugins/<id>/frontend, `webkit-plugin sync`); their bare imports resolve
# through plugins/node_modules -> ../web/node_modules (a committed symlink, excluded by .dockerignore: recreated here).
COPY plugins/ /src/plugins/
RUN ln -sfn ../web/node_modules /src/plugins/node_modules
RUN --mount=type=cache,target=/root/.npm \
    if [ -f package-lock.json ]; then npm ci; else npm install; fi
RUN npm run build --if-present

# Stage 2: Build static Go binary
FROM public.ecr.aws/docker/library/golang:1.26-alpine@sha256:d34389256c71ba781b9caf896befc399bc5327885fe91de8d3edf449a6c04b2c AS go-builder
WORKDIR /src
ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILT_AT=unknown
ARG MAIN_PKG=./cmd/server
ARG TARGETARCH=amd64

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY go/ ./go/
COPY cmd/ ./cmd/
COPY examples/ ./examples/
COPY plugins/ ./plugins/
COPY api/ ./api/
COPY contracts/ ./contracts/

RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH:-amd64} \
    go build -trimpath \
    -ldflags="-s -w -X github.com/hieunyit/webkit/go/webkit.Version=${VERSION} -X github.com/hieunyit/webkit/go/webkit.Commit=${COMMIT} -X github.com/hieunyit/webkit/go/webkit.BuildTime=${BUILT_AT}" \
    -o /out/webkit "${MAIN_PKG}"

# Stage 3: Distroless non-root runtime (SEC-22)
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
LABEL org.opencontainers.image.title="webkit" \
      org.opencontainers.image.description="webkit 1.0 modular monolith application"
WORKDIR /app
COPY --from=go-builder /out/webkit /webkit
COPY --from=web-builder /src/web/apps/demo/dist /app/web
COPY deploy/webkit.image.yaml /app/webkit.yaml
ENV WEBKIT_WEB_DIR=/app/web
EXPOSE 8080 9090
USER 65532:65532
ENTRYPOINT ["/webkit"]
CMD ["serve"]
