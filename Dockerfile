# ==============================================================================
# ChainRWA: Optimized Multi-Stage Docker Build
# ==============================================================================
# Builds minimal, secure, statically-linked binaries for the ChainRWA L1 daemon
# and visualizer tool with zero runtime cgo dependencies.
# ==============================================================================

# ------------------------------------------------------------------------------
# Stage 1: Build & Compilation
# ------------------------------------------------------------------------------
FROM golang:1.27-alpine AS builder

WORKDIR /app

# Install build dependencies
RUN apk add --no-cache git ca-certificates build-base

# Cache Go dependencies
COPY go.mod go.sum ./
RUN go mod download

# Copy full repository source
COPY . .

# Compile static Linux binaries
ENV CGO_ENABLED=0
ENV GOOS=linux
ENV GOARCH=amd64

RUN go build -ldflags="-s -w" -o /app/bin/chainrwa cmd/chainrwa/main.go
RUN go build -ldflags="-s -w" -o /app/bin/rwa-cli cmd/rwa-cli/main.go

# ------------------------------------------------------------------------------
# Stage 2: Minimal Production Runtime
# ------------------------------------------------------------------------------
FROM alpine:3.20

# Install curl for Docker health checks and root certificates
RUN apk add --no-cache ca-certificates curl tzdata

# Create dedicated non-root security principal
RUN addgroup -g 10001 -S chainrwa && \
    adduser -u 10001 -S chainrwa -G chainrwa

WORKDIR /chainrwa

# Copy compiled binaries and static web console
COPY --from=builder /app/bin/chainrwa /usr/local/bin/chainrwa
COPY --from=builder /app/bin/rwa-cli /usr/local/bin/rwa-cli
COPY --from=builder /app/web /chainrwa/web

# Create persistent data directory and assign ownership
RUN mkdir -p /chainrwa/data && \
    chown -R chainrwa:chainrwa /chainrwa

USER chainrwa:chainrwa

# Standard Ports: P2P Transport (9001), JSON-RPC & Telemetry (8545)
EXPOSE 9001 8545

# Default execution starts the ChainRWA validator daemon
ENTRYPOINT ["chainrwa"]
CMD ["-node-index=0", "-p2p-port=9001", "-rpc-port=8545", "-data-dir=/chainrwa/data"]
