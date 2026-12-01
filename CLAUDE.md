# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository. It is a short guide; the detail lives in `docs/`.

## Commands

```bash
make init              # Full setup: clean, install, config-gen, db-gen, tidy
make db-gen            # Generate the Ent client (go generate ./ent)
make tidy              # go mod tidy
make config-gen        # Generate Go config code from Pkl (needs config/Config.pkl)
make install           # Download and tidy Go modules
make build             # Build binary to build/tg-downloader
make coverage          # Run tests with coverage of ./src/..., fail below COVERAGE_THRESHOLD (default 70)
make run               # Clean build/, build, and run the application
make clean             # Remove build/ and env/
go test -race ./test/...   # Run the tests
```

## Stack

- Go 1.25.1 with `go-telegram-bot-api/v5`.
- Uber FX for dependency injection.
- SQLite through the Ent ORM. The database is a SQLite file, not in memory: driver `sqlite3`, DSN `file:database.db?_fk=1&_journal_mode=WAL` (`src/core/constants.go`). The file is `database.db` in the working directory and `/app/data/database.db` in Docker.
- Apple Pkl for type-safe configuration.
- yt-dlp and gallery-dl for downloads.

## Layout

```
src/
├── core/                # constants.go, converter.go, inline.go, link.go, logger/
├── features/
│   ├── bot/             # Telegram polling, commands, groups, inline queries (domain/, data/, interface/)
│   ├── media/           # Download and upload, inline download queue (domain/, data/)
│   ├── pottoken/        # Reachability check of the PO token server (domain/, data/)
│   └── system/          # Server load information (domain/, data/)
├── dependencies.go      # FX constructors
└── start.go             # StartBot lifecycle hook
config/                  # Example.pkl and templates/ tracked; Config.pkl ignored, never committed
ent/schema/              # Ent schemas (tracked, with ent/generate.go); the rest of ent/ is generated and ignored
env/                     # Generated from Pkl by make config-gen, ignored
test/<area>/<layer>/     # Tests, named <Subject>_test.go
```

The constructors live in `src/dependencies.go`; the startup order is described in `docs/architecture.md`.

## Conventions

- Interfaces are prefixed with `I` (`IBotService`, `IBotRepository`).
- Converters implement `core.Converter[From, To]`.
- `BotEvent` and the media events are sealed interfaces.
- Ids are int64 to match Telegram.
- Commands are scoped per chat type (direct or group) and per access level (`user` or `admin`); see `docs/commands.md`.
- Generated code (`env/`, generated `ent/`) is never committed; regenerate it with `make config-gen` and `make db-gen`.

## Inline mode

- Admin only; one supported link per query; a single video or photo.
- A link cached within 30 days (`core.MediaCacheTTL`) is offered directly; otherwise a "Downloading..." placeholder appears and the media is downloaded.
- Needs `cacheChatId` in the configuration. Events: `InlineQueryReceived`, `InlineResultChosen`. Cache table: `MediaCache`.
- Details: `docs/commands.md#inline-mode` and `docs/configuration.md#inline-mode-and-botfather-setup`.

## Docker

- The compose project is `tg-downloader-stack` with the services `tg-downloader` and `pot-server`.
- `pot-server` is exposed to the compose network only (port 4416) and is never published.
- Setup, updates and backups: `docs/deployment.md`.

## Docs

- `docs/architecture.md`: layers, startup, event and inline flow, data model, local development.
- `docs/commands.md`: commands and inline mode.
- `docs/configuration.md`: configuration keys and BotFather setup.
- `docs/deployment.md`: Docker deployment.

<!-- harness:begin -->
## Harness
This project uses the harness plugin from the claude-harness marketplace.
- Hard rules are printed at session start by the plugin; follow them.
- Start work with /harness:task, build with /harness:build, close with /harness:release.
- Durable state lives only under .tasks/; plans are in .tasks/<task-id>/plan/.
- Check host capabilities with /harness:doctor; prepare a host with /harness:setup.
- Replies use the language of the plugin option owner_language (default English).
- Never push, tag or merge without an explicit owner request; never print secrets.
<!-- harness:end -->
