FROM golang:1.22-alpine AS refresh-builder
WORKDIR /src
COPY refresh/ ./
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /refresh .
FROM caddy:2-alpine AS caddy
FROM alpine:3.20
RUN apk add --no-cache ca-certificates python3
RUN wget -O /tmp/core.gz https://github.com/MetaCubeX/mihomo/releases/download/v1.19.33/mihomo-linux-amd64-v1.19.33.gz && echo 'sha256:132f6f3edf9a65e62f04853aed3358472e0b2b7666daa8419edfa2ddf5bb6323  /tmp/core.gz' | sed 's/^sha256://' | sha256sum -c - && gunzip -c /tmp/core.gz > /usr/local/bin/core && rm /tmp/core.gz
COPY --from=caddy /usr/bin/caddy /usr/local/bin/edge
COPY --from=refresh-builder /refresh /usr/local/bin/refresh
COPY rootfs/ /
COPY scripts/ /opt/scripts/
RUN chmod +x /usr/local/bin/start.sh /usr/local/bin/core /usr/local/bin/edge /usr/local/bin/refresh
EXPOSE 8080
CMD ["/bin/sh", "/usr/local/bin/start.sh"]
