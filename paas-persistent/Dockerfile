FROM golang:1.22-alpine AS refresh-builder
WORKDIR /src
COPY refresh/ ./
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /refresh .

FROM caddy:2.11.9-alpine AS caddy

FROM alpine:3.20
LABEL org.opencontainers.image.source="https://github.com/WeyNiDrop/cf-sstp-home-broadband-skill"
RUN apk add --no-cache ca-certificates python3
# Mihomo linux-amd64 GOAMD64=v1 build (no AVX2 requirement), pinned + checksum-verified.
RUN wget -O /tmp/core.gz https://github.com/MetaCubeX/mihomo/releases/download/v1.19.33/mihomo-linux-amd64-v1-v1.19.33.gz \
 && echo '8ec92e7b2fdc6b853ba00156bab7e4e965c8b0d843b8c4ac8ab98795f02ad524  /tmp/core.gz' | sha256sum -c - \
 && gunzip -c /tmp/core.gz > /usr/local/bin/core \
 && rm /tmp/core.gz
COPY --from=caddy /usr/bin/caddy /usr/local/bin/edge
COPY --from=refresh-builder /refresh /usr/local/bin/refresh
COPY rootfs/ /
COPY scripts/ /opt/scripts/
RUN mkdir -p /etc/app/feed /etc/app/seeds /tmp/lists \
 && chmod 777 /etc/app/feed /etc/app/seeds /tmp/lists \
 && chmod +x /usr/local/bin/start.sh /usr/local/bin/core /usr/local/bin/edge /usr/local/bin/refresh
ENV HOME=/tmp PORT=8080
EXPOSE 8080
CMD ["/bin/sh", "/usr/local/bin/start.sh"]
