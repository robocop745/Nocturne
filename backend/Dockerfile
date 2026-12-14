FROM golang:1.26-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /server ./cmd/server

FROM debian:trixie-slim AS runtime
RUN sed -i 's|http://deb.debian.org|https://deb.debian.org|g' /etc/apt/sources.list.d/debian.sources
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates ffmpeg libvips42t64 gosu && rm -rf /var/lib/apt/lists/*
ENV NVIDIA_VISIBLE_DEVICES=void NVIDIA_DRIVER_CAPABILITIES=compute,video,utility
COPY --from=build /server /usr/local/bin/nocturne
COPY --chmod=755 entrypoint.sh /entrypoint.sh
EXPOSE 8080
USER 1000:1000
ENTRYPOINT ["/entrypoint.sh"]
