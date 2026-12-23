ARG GO_IMAGE=docker.m.daocloud.io/library/golang:1.26-bookworm
ARG RUNTIME_IMAGE=docker.m.daocloud.io/library/alpine:3.21

FROM ${GO_IMAGE} AS builder

ARG GOPROXY=https://goproxy.cn,direct
ENV GOPROXY=${GOPROXY} \
    CGO_ENABLED=0 \
    GOOS=linux \
    GOARCH=amd64 \
    GOEXPERIMENT=jsonv2

WORKDIR /src/backend

COPY backend/go.mod backend/go.sum ./
RUN go mod download

COPY backend/ ./
RUN go build -trimpath -ldflags="-s -w" -o /out/mcp-gateway ./cmd

FROM ${RUNTIME_IMAGE} AS runtime

RUN apk add --no-cache ca-certificates tzdata \
    && mkdir -p /data /app/configs \
    && chown -R 65532:65532 /data /app

COPY --from=builder /out/mcp-gateway /usr/local/bin/mcp-gateway
COPY backend/configs/config.enterprise.toml /app/configs/config.enterprise.toml

WORKDIR /app

ENV VEKEN_MCP_GATEWAY_CONFIG=/app/configs/config.enterprise.toml \
    VEKEN_MCP_ENTERPRISE_MODE=true \
    VEKEN_MCP_DATA_ADDR=0.0.0.0:18083 \
    VEKEN_MCP_ADMIN_ADDR=0.0.0.0:18084 \
    TZ=Asia/Shanghai

USER 65532:65532

EXPOSE 18083 18084

HEALTHCHECK --interval=15s --timeout=3s --start-period=10s --retries=3 \
    CMD ["/usr/local/bin/mcp-gateway", "-healthcheck"]

ENTRYPOINT ["/usr/local/bin/mcp-gateway"]
