# Runs a binary built beforehand, because compiling the Telegram schema needs
# more memory than a small server can spare:
#   CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o mcp-telegram ./cmd/mcp-telegram
FROM alpine:3
# ffmpeg and poppler read the audio, video and PDF files of messages.
RUN apk add --no-cache ca-certificates tzdata ffmpeg poppler-utils \
    && adduser -D -u 10001 app \
    && install -d -o app -g app -m 700 /data
COPY mcp-telegram /usr/local/bin/mcp-telegram
USER app
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s CMD wget -qO- http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["mcp-telegram"]
CMD ["serve", "--config", "/config/config.yaml", "--http", ":8080"]
