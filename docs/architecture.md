# Architecture

This page describes how the tg-downloader bot is organised: the layers, how the application starts, how an update travels from Telegram to a reply, how inline mode and its media cache work, what the database holds, how the PO token server fits in, and how to set up a local checkout. The project overview and the quick start are in [README.md](../README.md).

The bot is written in Go and wired with Uber FX. It talks to Telegram through `go-telegram-bot-api/v5`, stores state in SQLite through the Ent ORM, and reads its configuration from a Pkl file that is turned into typed Go code.

## Layers

The code lives under `src/`. It is split into features; every feature has a `domain/` package (entities, repository and service interfaces) and a `data/` package (implementations).

| Feature | Packages | Role |
|---|---|---|
| `bot` | `domain/{entity,repository,service}`, `data/{repository,converter}`, `interface/` | Telegram polling, update conversion, commands, group management, inline queries. The `interface/` package holds `BotController`, the entry point for events. |
| `media` | `domain/{entity,repository,service}`, `data/{repository,repository/strategy,service}` | Download and upload of media, the inline download queue, media events. |
| `pottoken` | `domain/repository`, `data/repository` | Reachability check of the PO token server. |
| `system` | `domain/{entity,repository}`, `data/repository` | Server load information for the load report. |

Shared code lives in `src/core/`:

| File or package | Content |
|---|---|
| `constants.go` | Config path, database driver and source, command keys, inline constants, `core.MediaCacheTTL`, `core.BotAllowedUpdates`. |
| `link.go` | `core.NormalizeLink`, the canonical form of a link used as the cache key. |
| `inline.go` | Inline result id helpers (`InlineResultID`) and `CacheChatID`. |
| `converter.go` | The generic `core.Converter[From, To]` and `core.Codec`. |
| `logger/` | The logger and the writer that redacts the bot token. |

Two rules apply across the code:

- Interfaces are prefixed with `I`, for example `IBotService`, `IBotRepository`, `IBotCacheRepository`, `IMediaCacheRepository`, `ITaskRepository`, `IMediaService`, `IMediaDownloadRepository`, `IMediaUploadRepository`, `IPOTokenRepository`, `ISystemRepository` and `IBotController`.
- Converters implement `core.Converter[From, To]`: `Convert()` and `Parse()` return a `core.Codec`.

Dependencies point inward: the controller depends on services, services depend on repository interfaces, and the `data/` packages implement those interfaces.

```text
 Telegram
    |
    v
 data/repository      BotRepository (polling, replies)
    |  update
    v
 data/converter       UpdateToBotEventConverter -> BotEvent
    |  event channel
    v
 interface/           BotController (one goroutine per event)
    |
    v
 domain/service       BotService      MediaService
    |                     |
    v                     v
 domain/repository    interfaces (IBotCacheRepository, IMediaCacheRepository, ...)
    ^                     ^
    |                     |
 data/repository      Ent + SQLite, Telegram API, yt-dlp / gallery-dl
```

## Startup and wiring

Three files form the entry point:

- `main.go` builds the FX application, installs a log writer that redacts the bot token, and listens for SIGINT and SIGTERM through `signal.NotifyContext`. When a signal arrives it calls `app.Stop`.
- `src/dependencies.go` holds the constructors.
- `src/start.go` holds `StartBot`, the lifecycle hook.

`main.go` provides the constructors in this order:

1. `NewBotConfiguration` loads `config/Config.pkl` through `env.LoadFromPath` (path from `core.DownloaderConfigPath`).
2. `NewLoggerStrategies` and `NewLogger`, with `NewFxLogger` as the FX logger.
3. `NewBotAPI` creates the Telegram client.
4. `NewDatabase` opens SQLite through Ent. It creates the schema on start (`client.Schema.Create`) and closes the client on stop.
5. `NewBotRepository`, `NewSystemRepository`, `NewBotCacheRepository`, `NewTaskRepository` and `NewMediaCacheRepository`.
6. `NewMediaDownloadRepository` and `NewMediaUploadRepository`.
7. `NewPOTokenChecker`, which registers its own lifecycle hook.
8. `NewBotService` (it receives the media cache repository and the PO token checker), `NewMediaService` and `NewBotController`.

The last item is `fx.Invoke(src.StartBot)`. Its start hook calls `botController.Initialize()`; its stop hook calls `botController.Dispose()`, which stops the media workers.

## Event flow

1. `BotRepository.ReceiveEvents` polls Telegram with `AllowedUpdates` set to `core.BotAllowedUpdates`: `message`, `inline_query` and `chosen_inline_result`. The offset, timeout and limit come from the configuration.
2. Each update goes through `UpdateToBotEventCodec.Convert`:
   - an inline query becomes `InlineQueryReceived` (query text trimmed, `Link` filled when the text holds a supported link, empty otherwise);
   - a chosen inline result becomes `InlineResultChosen`;
   - an update without a message gives nil, and a nil result is dropped;
   - any other message is parsed as a group or a direct command.
3. Events enter a buffered channel whose size is the configured update limit. `BotService.GetBotEvents` returns that channel.
4. `BotController.Initialize` starts three goroutines: `mediaService.StartWorkers()`, `processEvents()` and `processMediaEvents()`.
5. Every event is handled in its own goroutine: `handleEvent` runs `updateCommands` and then `handleBusinessLogic`.

The `BotEvent` interface is sealed by an unexported `isBotEvent()` method. The implementations are `ActivateGroup`, `DeactivateGroup`, `GetServerLoad`, `DirectGetBotCommands`, `GroupGetBotCommands`, `GetAllGroups`, `DeleteGroup`, `StartBot`, `GetResource`, `ErrorDirect`, `ErrorGroup`, `IgnoreCommand`, `InlineQueryReceived` (fields `QueryID`, `UserID`, `UserName`, `Text`, `Link`) and `InlineResultChosen` (fields `ResultID`, `InlineMessageID`, `UserID`, `UserName`, `Query`, `Link`).

For `InlineQueryReceived` the controller calls `HandleInlineQuery(QueryID, UserName, Link)`. For `InlineResultChosen` it calls `HandleInlineResultChosen`; when that returns true, the controller calls `mediaService.ProcessInlineMedia(Link, InlineMessageID)`, and an error from it goes to `HandleInlineMediaFailure`. Errors of inline events are logged and are not sent to a chat.

The media feature publishes its own sealed set of events (`isMediaEvent()`): `MediaUploadStarted`, `MediaProcessSuccess`, `MediaProcessFailure`, `MediaInlineReady` and `MediaInlineFailure`. They reach `handleMediaEvent`; `MediaInlineReady` goes to `HandleInlineMediaReady` and `MediaInlineFailure` goes to `HandleInlineMediaFailure`.

## Inline flow

Inline mode lets an admin type the bot name and a link in any chat and get the media back. The flow is split in a query step, a chosen-result step and a download step.

**Access gate.** `inlineAccessAllowed` requires a configured cache chat (`core.CacheChatID`), a non-empty username, an admin user and a valid link. Otherwise the bot answers with an empty list.

**Query.** The link goes through `core.NormalizeLink`, then `mediaCacheRepo.FindByLink(norm, core.MediaCacheTTL)` looks for a row.

- A hit gives one cached video or photo result. Its result id starts with `cm:` followed by the first 32 hex characters of a SHA-256 of the link (`core.InlineResultCachedPrefix`). Telegram sends the stored file id directly, so no download happens.
- A miss, or a lookup error, gives a placeholder article. Its result id starts with `dl:` (`core.InlineResultPlaceholderPrefix`), its text is `core.InlinePlaceholderText` and it carries a URL button named "Source".
- Answers are personal and use `core.InlineCacheTimeSeconds` (1 second) as the cache time.

**Chosen result.** The event is ignored when `InlineMessageID` is empty (a cached hit was chosen) or when the result id lacks the `dl:` prefix. A non-admin is ignored too. Then the cache is checked again to cover a race: on a hit the inline message is edited with the stored file id and nothing is downloaded; if that edit fails, the row is deleted and the flow falls back to a download.

**Download.** `ProcessInlineMedia` merges identical normalized links into one job (the `inflight` map). Jobs go to a queue of `core.InlineQueueSize` (16) entries; a full queue returns `ErrInlineQueueFull`. A worker downloads the link and accepts exactly one video or one photo; anything else fails with `core.InlineErrNotSingleMedia`. The size limit is the smaller of 50 MB and `MaxFileSizeMB`. The worker uploads the file to the cache chat (`UploadVideoWithFileID` or `UploadPhotoWithFileID`) and emits `MediaInlineReady` once per waiting message.

**Ready and failure.** `HandleInlineMediaReady` saves the file id with the `Save` upsert and then calls `EditInlineMedia`. If the edit fails, `EditInlineText(core.InlineErrEditFailed)` informs the user. On failure the inline message is replaced with the error text, prefixed with a cross mark.

## Data model

The schemas are in `ent/schema/`; Ent generates the client from them (the generated part of `ent/` is not committed, while `ent/schema/` and `ent/generate.go` are; see [Local development](#local-development)).

| Ent schema | Table | Fields |
|---|---|---|
| `DbGroup` | `db_groups` | `identificator` (unique string), `adminUserName` (non-empty, column `admin_user_name`) |
| `Task` | `tasks` | `link` (unique), `groupIDs` (JSON list of int64), `statusMessageIDs` (optional JSON map of int64 to int), `status` (default `pending`) |
| `User` | `users` | none besides the id |
| `MediaCache` | `media_caches` | `link` (non-empty, unique, the normalized link), `fileID` (column `file_id`), `mediaKind` (column `media_kind`, `video` or `photo`), `createdAt` (default now, immutable, column `created_at`), `updatedAt` (default now, refreshed on update, column `updated_at`) |

The database is a SQLite file. `core.DatabaseSource` is `file:database.db?_fk=1&_journal_mode=WAL`: a file named `database.db` in the working directory of the process, with foreign keys on and the write-ahead log enabled. In the Docker image the working directory is `/app/data`, so the file is `/app/data/database.db`. The file is not in memory and survives restarts. The schema is created on start by `NewDatabase`.

The schema of the media cache is defined in [mediacache.go](../ent/schema/mediacache.go). The repository is `MediaCacheRepository` with `FindByLink(link, maxAge)`, `Save` and `DeleteByLink`. It is built by `NewMediaCacheRepository(database)`; `NewMediaCacheRepositoryWithClock(database, now)` takes a clock for tests.

### Media cache age limit

`core.MediaCacheTTL` is 30 days. The limit is applied when a row is read: `FindByLink(link, maxAge)` adds the filter `updatedAt >= now - maxAge` whenever `maxAge` is positive. A row that is exactly 30 days old is still a hit. An older row is a miss; it is not deleted. The next successful upload for that link replaces it, because `Save` is an upsert that refreshes `updatedAt` and keeps `createdAt`.

A stale file id cannot be detected when it sits inside a directly answered cached result, because Telegram resolves the id on its side. The age limit bounds that risk. When a specific link keeps returning a broken cached result inside the 30-day window, the operator can remove the row by hand. This is a state-changing step and it is done by the operator, not by the bot.

The stored link is the `core.NormalizeLink` form: trimmed, lower-case host, no fragment, a trailing slash removed from every path except the root path `/`, the tracking keys `utm_source`, `utm_medium`, `utm_campaign`, `utm_term`, `utm_content`, `fbclid`, `igsh`, `igshid`, `si` and `feature` removed, and the remaining query sorted. Put that form in place of `<normalized link>` in the statement below, then run the statement against `database.db`:

```sql
DELETE FROM media_caches WHERE link = '<normalized link>';
```

With Docker, run the same statement inside the `tg-downloader` service against `/app/data/database.db`:

```bash
docker compose exec tg-downloader python -c "import sqlite3; c = sqlite3.connect('/app/data/database.db'); c.execute(\"DELETE FROM media_caches WHERE link = '<normalized link>'\"); c.commit()"
```

After the row is gone, the next inline query for that link shows the placeholder and the upload stores a fresh row.

## PO token server

Some downloads need a PO token. The bot does not generate it: yt-dlp gets it from the bgutil-ytdlp-pot-provider server through the `bgutil-ytdlp-pot-provider` plugin. The bot only checks that the server is reachable.

The `POTokenConfiguration` class in [the Pkl template](../config/templates/TgDownloaderConfig.pkl) has two keys:

- `providerUrl`: the URL of the server. A null or empty value disables the check. The example config uses `http://127.0.0.1:4416`.
- `healthCheckIntervalSeconds`: the check period, a positive integer (900 in the example config).

`NewPOTokenChecker` registers an FX hook only when `providerUrl` is set; otherwise no hook is registered and `IsReachable()` is always false. On start it runs one check synchronously; a failure is logged and is not fatal. Then a ticker goroutine repeats the check at the configured interval. A check is a TCP dial with a 2 second timeout to the host and port of `providerUrl`. Transitions are logged: online, back online, and went unreachable. `BotService` reads `IsReachable()` and `ProviderURL()` for the server-load report.

In Docker the server is the `pot-server` service of `docker-compose.yml` (image `brainicism/bgutil-ytdlp-pot-provider` tag 2.0.2). Its port 4416 is open to the compose network only and is not published to the host. For local development `dev.sh` clones tag 1.3.1 of the provider into `~/bgutil-ytdlp-pot-provider` and builds it, but only when that directory is missing. It starts the server in the background on port `4416` only when the build directory `server/build` of that clone exists. The two pins are set independently: `dev.sh` pins 1.3.1 and the compose file pins 2.0.2.

## Local development

### Prerequisites

The repository does not commit generated code. Neither `env/` (Go code generated from Pkl) nor the generated part of `ent/` exists in a fresh checkout. Generate both with three commands, in this order:

```bash
go mod download all
go tool pkl-gen-go config/templates/TgDownloaderConfig.pkl
go generate ./ent
```

`go tool pkl-gen-go` works because `go.mod` declares it as a tool dependency. Rerun these commands after changing the Pkl template or anything under `ent/schema/`.

`config/Config.pkl` is the real configuration. Copy it from `config/Example.pkl`, fill in your values, and never commit it (it is ignored by git). The bot token in the example is a placeholder and is invalid by design. `make config-gen` and `make init` need that file to exist.

### Targets

The targets are defined in [the Makefile](../Makefile).

| Command | What it does |
|---|---|
| `make init` | Full setup: runs `make clean`, `make install`, `make config-gen`, `make db-gen` and `go mod tidy`. |
| `make config-gen` | Removes `env/`, evaluates `config/Config.pkl`, and regenerates the Go config code with `go tool pkl-gen-go`. |
| `make db-gen` | Runs `go generate ./ent`. |
| `make build` | Builds the binary to `build/tg-downloader`. |
| `make run` | Removes `build/`, builds, and starts `./build/tg-downloader`. |
| `make coverage` | Runs the tests with coverage of `./src/...`, writes `build/coverage.out`, and fails when the total is below 70 percent. |

The remaining targets are `make install` (download and tidy modules), `make tidy` and `make clean` (removes `build/` and `env/`).

### Local script

[dev.sh](../dev.sh) prepares a machine from scratch and starts the bot. It needs Homebrew. It installs Go, Pkl, ffmpeg, Node and pipx, installs yt-dlp and gallery-dl, and clones and builds the PO token server under the home directory when that clone is missing. When `config/Config.pkl` is absent it asks for the bot token, the admin user and the bot name. Then it runs `make init` and `make build`, starts the PO token server in the background on port 4416 when its build directory exists, and runs `./build/tg-downloader`.

### Tests

```bash
go test -race ./test/...
```

Tests live under `test/` and follow the layout `test/<area>/<layer>/<Subject>_test.go`. The areas are `app`, `bot` (with `controller`, `converter`, `repository` and `service`), `config`, `core`, `media` (`repository` and `service`), `pottoken` (`repository`) and `system` (`repository`).
