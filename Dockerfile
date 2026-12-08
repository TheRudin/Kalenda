# Stage 1: Build SvelteKit static Web-UI
FROM node:22-alpine AS web-builder
WORKDIR /src/web
COPY web/package.json web/package-lock.json* ./
RUN npm ci || npm install
COPY web/ ./
RUN npm run build

# Stage 2: Build Go 1.24 single binary with embedded Web-UI (Pure Go, CGO_ENABLED=0)
FROM golang:1.24-alpine AS go-builder
WORKDIR /src/server
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
COPY --from=web-builder /src/server/internal/webui/dist ./internal/webui/dist
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/kalenda-server ./cmd/kalenda-server

# Stage 3: Slim Debian runtime with FFmpeg, Intel/AMD VA-API, and Vulkan drivers
FROM debian:bookworm-slim AS runtime
ARG TARGETARCH
RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates \
    ffmpeg \
    mesa-va-drivers \
    mesa-vulkan-drivers \
    libvulkan1 \
    vainfo \
    && if [ "$TARGETARCH" = "amd64" ]; then \
        apt-get install -y --no-install-recommends intel-media-va-driver i965-va-driver; \
    fi \
    && rm -rf /var/lib/apt/lists/*

RUN mkdir -p /data /media /dev/shm/kalenda
COPY --from=go-builder /out/kalenda-server /usr/local/bin/kalenda-server

ENV KALENDA_LISTEN_ADDR=:8096 \
    KALENDA_DATA_DIR=/data \
    KALENDA_MEDIA_DIRS=/media \
    KALENDA_TRANSCODE_DIR=/dev/shm/kalenda \
    KALENDA_HWACCEL=vaapi

EXPOSE 8096
VOLUME ["/data", "/media"]

ENTRYPOINT ["/usr/local/bin/kalenda-server"]
