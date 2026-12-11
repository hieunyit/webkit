# syntax=docker/dockerfile:1.7

# Stage 1: Build React SPA
FROM node:24-alpine AS web-builder
WORKDIR /src/web
COPY web/ ./
RUN if [ -f package-lock.json ]; then npm ci; else npm install; fi
RUN npm run build --if-present

# Stage 2: Build static Go binary
FROM golang:1.26-alpine AS go-builder
WORKDIR /src
ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILT_AT=unknown
ARG MAIN_PKG=./cmd/server

COPY go.mod go.sum ./
RUN go mod download

COPY go/ ./go/
COPY cmd/ ./cmd/
COPY examples/ ./examples/
COPY api/ ./api/
COPY --from=web-builder /src/web/ ./web/

RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath \
    -ldflags="-s -w -X github.com/hieunyit/webkit/go/webkit.Version=${VERSION} -X github.com/hieunyit/webkit/go/webkit.Commit=${COMMIT} -X github.com/hieunyit/webkit/go/webkit.BuildTime=${BUILT_AT}" \
    -o /out/webkit "${MAIN_PKG}"

# Stage 3: Distroless non-root runtime (SEC-22)
FROM gcr.io/distroless/static-debian12:nonroot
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
