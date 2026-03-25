# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM golang:1.26-bookworm AS builder
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN arch="${TARGETARCH:-$(go env GOARCH)}" && \
    CGO_ENABLED=0 GOOS=linux GOARCH="${arch}" go build -trimpath -ldflags="-s -w" -o /mini-gotenberg .

# Multi-arch manifest: pull matches host unless you pin --platform when building/running.
# https://github.com/chromedp/docker-headless-shell
FROM chromedp/headless-shell:latest

USER root
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
    ca-certificates \
    curl \
    fonts-dejavu \
    && rm -rf /var/lib/apt/lists/*

COPY --from=builder /mini-gotenberg /usr/local/bin/mini-gotenberg
COPY docker-entrypoint.sh /usr/local/bin/docker-entrypoint.sh
RUN chmod +x /usr/local/bin/docker-entrypoint.sh /usr/local/bin/mini-gotenberg

ENV LISTEN=:3000

EXPOSE 3000

ENTRYPOINT ["/usr/local/bin/docker-entrypoint.sh"]