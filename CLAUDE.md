# mcp-telegram

MCP-сервер на Go для интеграции Claude Code с Telegram через User API (MTProto). Использует gotd/td и официальный MCP Go SDK.

## Architecture

- `cmd/mcp-telegram/main.go` — точка входа
- `internal/config` — YAML-конфиг
- `internal/acl` — ACL-движок (белый список чатов, гранулярные права)
- `internal/telegram` — долгоживущий Telegram-клиент, peer resolution через peers.Manager
- `internal/tools` — MCP-инструменты, по одному файлу на инструмент; полный список в README.md
- `internal/ratelimit` — глобальный rate limiter

## Verification Commands

After making code changes, run:

```bash
# Build
go build ./...

# Test
go test ./...

# Vet
go vet ./...
```
