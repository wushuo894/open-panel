FROM node:22-alpine AS ui-builder
WORKDIR /src/open-panel-ui
RUN corepack enable && corepack prepare pnpm@latest --activate
COPY open-panel-ui/package.json open-panel-ui/pnpm-lock.yaml open-panel-ui/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY open-panel-ui/ ./
RUN pnpm build

FROM golang:1.26-alpine AS go-builder
ARG TARGETOS=linux
ARG TARGETARCH=amd64
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum VERSION ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY web/embed.go ./web/embed.go
COPY --from=ui-builder /src/open-panel-ui/dist ./web/dist
RUN APP_VERSION=$(cat VERSION 2>/dev/null || echo "${VERSION}") && \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags "-s -w -X main.Version=${APP_VERSION}" -o /out/open-panel ./cmd/open-panel

FROM alpine:3.21
RUN apk add --no-cache ca-certificates su-exec tzdata

COPY docker/run.sh /run.sh
COPY docker/exec.sh /exec.sh
COPY --from=go-builder /out/open-panel /usr/app/open-panel

WORKDIR /usr/app
VOLUME ["/config"]

ENV PUID=0 PGID=0 UMASK=022
ENV SERVER_PORT=57788 OPEN_PANEL_CONFIG_DIR=/config TZ=Asia/Shanghai

EXPOSE ${SERVER_PORT}
RUN sed -i 's/\r//g' /*.sh && chmod +x /*.sh /usr/app/open-panel
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -q -O /dev/null "http://127.0.0.1:${SERVER_PORT}/api/public/health" || exit 1
CMD ["/exec.sh"]
