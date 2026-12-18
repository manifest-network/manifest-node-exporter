FROM golang:1.27.5-trixie@sha256:0927a69e8e51ee2a7c8a9eebd81faf0dc9b363f3192a7e84f8c9b41635565f3c AS builder

WORKDIR /app

# Cache verified modules independently of the exporter sources.
COPY go.mod go.sum ./
RUN go mod download && go mod verify

COPY cmd ./cmd
COPY cmd-bin ./cmd-bin
COPY pkg ./pkg

ARG VERSION=dev
RUN CGO_ENABLED=0 go build -tags manifest,manifest_node_exporter \
    -ldflags "-s -w -X github.com/manifest-network/manifest-node-exporter/cmd/manifest-node-exporter.Version=${VERSION}" \
    -o manifest-node-exporter ./cmd-bin/manifest-node-exporter

FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0

RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get upgrade -y \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends ca-certificates curl \
    && rm -rf /var/lib/apt/lists/*

COPY --from=builder /app/manifest-node-exporter /usr/local/bin/manifest-node-exporter

ENTRYPOINT ["/usr/local/bin/manifest-node-exporter"]
