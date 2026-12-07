FROM alpine:3.21
ARG TARGETOS=linux
ARG TARGETARCH=amd64

RUN apk add --no-cache ca-certificates su-exec tzdata

COPY docker/run.sh /run.sh
COPY docker/exec.sh /exec.sh
COPY release/open-panel-${TARGETOS}-${TARGETARCH} /usr/app/open-panel

WORKDIR /usr/app
VOLUME ["/config"]

ENV PUID=0 PGID=0 UMASK=022
ENV SERVER_PORT=57788 OPEN_PANEL_CONFIG_DIR=/config TZ=Asia/Shanghai

EXPOSE ${SERVER_PORT}
RUN sed -i 's/\r//g' /*.sh && chmod +x /*.sh /usr/app/open-panel
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -q -O /dev/null "http://127.0.0.1:${SERVER_PORT}/api/public/health" || exit 1
CMD ["/exec.sh"]
