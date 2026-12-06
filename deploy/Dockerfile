# syntax=docker/dockerfile:1
# Signalbox gateway image. Build context: the repository root.
#   docker build -f deploy/Dockerfile -t signalbox:dev .

# Stage web: builds the React UI into /src/web/dist/app.
FROM oven/bun:1.4.5@sha256:3aa040e5445efa09d75bb428a64ba50db13e2b3ac9b6b0c7f145615f62b2ee18 AS web
WORKDIR /src/web
COPY web/package.json web/bun.lock ./
RUN --mount=type=cache,target=/root/.bun/install/cache \
    bun install --frozen-lockfile
COPY web/ ./
RUN bun run build

# Stage gateway: builds the static Go binary with the UI embedded.
FROM golang:1.27.4@sha256:6c84d962396dfb090cedb41e7ec9e9f979888641bb159a317a2bcb11c4f99bd5 AS gateway
# VERSION is the gateway version reported in downstream server info.
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY web/embed.go web/embed.go
COPY --from=web /src/web/dist/app web/dist/app
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" \
    -o /out/signalbox ./cmd/signalbox
# /out/data is the empty directory that the runtime stage turns into the data volume.
RUN mkdir -p /out/data

# Stage runtime: distroless image without a shell, running as the nonroot user.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5 AS runtime
COPY --from=gateway /out/signalbox /signalbox
# A new named volume copies this ownership, so the gateway can write its database and master key.
COPY --from=gateway --chown=65532:65532 /out/data /data
USER 65532:65532
ENV SIGNALBOX_DATA_DIR=/data
EXPOSE 8080
VOLUME /data
# The image has no shell or curl, so the binary checks its own /healthz endpoint.
HEALTHCHECK --interval=10s --timeout=3s --start-period=10s --retries=3 \
    CMD ["/signalbox", "healthcheck"]
ENTRYPOINT ["/signalbox"]
CMD ["serve"]
