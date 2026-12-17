FROM golang:1.26-trixie AS toolchain

FROM toolchain AS build
WORKDIR /src
COPY go.mod go.sum ./
# Go reads additional PEM roots from /etc/ssl/certs on Linux.
RUN --mount=type=secret,id=build_ca,target=/etc/ssl/certs/nocturne-build.pem \
    go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /server ./cmd/server

FROM debian:trixie-slim AS runtime
# Bootstrap HTTPS before ca-certificates is installed. Keep private trust build-only.
RUN --mount=type=bind,from=toolchain,source=/etc/ssl/certs/ca-certificates.crt,target=/run/public-ca.pem \
    --mount=type=secret,id=build_ca \
    --mount=type=tmpfs,target=/run/apt-trust \
    set -eu; \
    bundle=/run/apt-trust/ca.pem; \
    cp /run/public-ca.pem "$bundle"; \
    if [ -f /run/secrets/build_ca ]; then \
        cat /run/secrets/build_ca >> "$bundle"; \
    fi; \
    chmod 644 "$bundle"; \
    sed -i 's|^URIs: http://deb\.debian\.org/|URIs: https://deb.debian.org/|' /etc/apt/sources.list.d/debian.sources; \
    apt-get -o Acquire::https::CaInfo="$bundle" update --error-on=any; \
    apt-get -o Acquire::https::CaInfo="$bundle" install -y --no-install-recommends \
        ca-certificates curl ffmpeg libvips42t64 gosu; \
    rm -rf /var/lib/apt/lists/*
ENV CUDA_CACHE_PATH=/appdata/cache/cuda CUDA_CACHE_DISABLE=0
ENV NVIDIA_VISIBLE_DEVICES=void NVIDIA_DRIVER_CAPABILITIES=compute,video,utility
COPY --from=build /server /usr/local/bin/nocturne
COPY --chmod=755 entrypoint.sh /entrypoint.sh
EXPOSE 8080
USER 1000:1000
HEALTHCHECK --interval=10s --timeout=4s --start-period=20s CMD curl -fsS http://127.0.0.1:8080/api/health || exit 1
ENTRYPOINT ["/entrypoint.sh"]
