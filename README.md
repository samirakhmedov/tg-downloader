# Telegram Media Downloader Bot

A Telegram bot for downloading media from popular social media platforms including Instagram, TikTok, YouTube, Twitter/X, Pinterest, and Reddit. Built with clean architecture principles using Go.

## Features

- **Multi-Platform Support** — Download videos and photos from Instagram, TikTok, YouTube, Twitter/X, Pinterest, Reddit, and anything else yt-dlp supports
- **gallery-dl Fallback** — Optional second engine for multi-image posts (Pinterest, Instagram, Twitter/X, TikTok): used only after every yt-dlp strategy fails, per-file size limit enforced, results sent as albums
- **Album Support** — Batch upload of multi-item posts (photos + videos) with automatic chunking (up to 10 items per album)
- **Format Strategies** — Per-link cascading format fallback (best -> 720p -> worst) configurable in Pkl
- **Concurrent Processing** — Worker pool with configurable worker count, polling interval, and retry logic
- **Group Management** — Activate/deactivate groups for media downloading with admin controls
- **Context-Aware Commands** — Different command sets for direct messages vs group chats
- **Type-Safe Configuration** — Apple Pkl for configuration with compile-time validation and template-based deployment
- **Docker Support** — Multi-stage Docker build for arm64 and amd64 with a pinned PO Token server, health checks, resource limits and a non-root user
- **One-Command Deployment** — VPS install script (`install.sh`) and local dev setup (`dev.sh`)
- **PO Token Integration** — Automatic YouTube Proof-of-Origin token handling via bgutil plugin

## Inline Mode

Use the bot from any chat, even ones it was not added to: type `@yourbot <link>` and pick the
"Download media" result. A placeholder is posted, then replaced with the downloaded photo/video.

Setup:
1. In @BotFather: `/setinline` (enable inline mode) and `/setinlinefeedback` → `Enabled` (100%).
2. Set `telegramConfiguration.inlineCacheChatId` to a private chat the bot can post to (e.g. your own
   DM with the bot, after sending it `/start`). Telegram cannot upload new files into inline messages,
   so media is uploaded there once to obtain a `file_id`. Leave it unset to disable inline mode.
3. Run `make config-gen` and restart.

Limits: an inline message holds one media item, so multi-item posts send the first item only.

## Architecture

The application follows clean architecture with domain-driven design:

```
src/
├── core/                        # Constants, logger, utilities
│   └── logger/                  # Pluggable logging strategies
├── features/
│   ├── bot/                     # Telegram bot core
│   │   ├── interface/           # BotController (entry point)
│   │   ├── domain/              # Events, services, repository interfaces
│   │   └── data/                # Repository implementations, converters
│   ├── media/                   # Media download & upload pipeline
│   │   ├── domain/              # MediaItem, DownloadResult, strategies
│   │   └── data/                # yt-dlp integration, Telegram upload
│   ├── pottoken/                # YouTube PO Token health checking
│   └── system/                  # Server monitoring (CPU, memory, uptime)
├── dependencies.go              # Uber FX module wiring
└── start.go                     # Application lifecycle hook
```

### Key Patterns

- **Event-Driven Architecture** — Telegram updates converted to typed domain events (sealed interface with 13 event types)
- **Repository Pattern** — Interfaces for all data access (bot, cache, task, media, system)
- **Dependency Injection** — Uber FX for clean composition and lifecycle management
- **Strategy Pattern** — Cascading download format strategies with per-link configuration
- **Worker Pool** — Concurrent media processing with configurable pool size

## Quick Start

### Prerequisites

- **Go 1.25.1** or later
- **Apple Pkl** — Configuration generation (`pkl`, `pkl-gen-go`)
- **yt-dlp** — Media downloading
- **ffmpeg** — Media processing
- **Node.js 20+** — PO Token server (optional, for YouTube)

### Local Development (macOS)

The `dev.sh` script handles everything — installs dependencies via Homebrew, sets up the PO Token server, generates config interactively, builds and runs:

```bash
./dev.sh
```

This will:
1. Install Go, Pkl, ffmpeg, Node.js, yt-dlp via Homebrew/pipx
2. Clone and build the PO Token server
3. Prompt for bot token, admin username, and bot name (first run only)
4. Build the bot and start both services

### Manual Setup

1. **Clone and configure:**
   ```bash
   git clone <repository-url>
   cd tg-downloader
   ```

2. **Create `config/Config.pkl`** from the [Example](config/Example.pkl):
   ```pkl
   amends "templates/TgDownloaderConfig.pkl"

   telegramConfiguration {
       tgBotApiKey = "YOUR_BOT_TOKEN"
       botName = "your_bot_name"
   }

   authConfiguration {
       admininstrators {
           new { userName = "your_username" }
       }
   }

   commandConfiguration {
       commands { ... }
       supportedLinks { ... }
   }

   commonDownloaderConfiguration {
       ytdlpExecutablePath = "/path/to/yt-dlp"
   }
   ```

3. **Build and run:**
   ```bash
   make init    # clean, install deps, generate config & ent code, tidy
   make run     # build and run
   ```

### Development Commands

```bash
make init          # Full setup: clean, install, config-gen, db-gen, tidy
make config-gen    # Regenerate Go code from Pkl config files
make db-gen        # Regenerate Ent ORM code from schemas
make build         # Build binary to build/tg-downloader
make coverage      # Run tests with coverage over ./src/..., fail below 70%
make run           # Clean, build, and run
make clean         # Remove build artifacts, generated code, go.sum
make tidy          # go mod tidy
```

### Testing

`make coverage` runs `go test -count=1 -coverpkg=./src/... ./...` and reads the total statement coverage. `-coverpkg=./src/...` is needed because the tests live under `test/`, so without it only the test packages would be measured instead of the code under `src/`. The target prints the total and exits non-zero when it is below the threshold.

- `COVERAGE_THRESHOLD` (default `70`): minimum total percentage, for example `make coverage COVERAGE_THRESHOLD=80`.
- `COVERAGE_PROFILE` (default `build/coverage.out`): where the profile is written; `build/` is gitignored.

Before the first run, generate the code the tests import: `make config-gen` (fills `env/`) and `make db-gen` (fills `ent/`). The SQLite driver uses cgo, so a C compiler must be installed.

## Deployment

### VPS Installation (Ubuntu/Debian)

The `install.sh` script provides a complete 16-step production setup:

```bash
sudo bash install.sh
```

It installs all system dependencies (Go, Pkl, Node.js, yt-dlp, gallery-dl, ffmpeg, iptables), creates a dedicated `tgbot` user, prompts for configuration, builds the bot, sets up systemd services for both the bot and PO Token server, and configures weekly yt-dlp auto-updates.

**Update an existing installation:**
```bash
sudo bash install.sh --update
```

`--update` also backfills gallery-dl (when it is missing) and the PO Token localhost-only drop-in on existing installations.

**Service management:**
```bash
journalctl -u tg-downloader.service -f    # Bot logs
journalctl -u pot-server.service -f        # PO Token server logs
systemctl restart tg-downloader.service    # Restart bot
```

### Docker

Docker is an alternative to `install.sh`; production deployments stay on systemd. The stack has two services: `tg-downloader` (the bot) and `pot-server` (the bgutil PO Token server, only reachable on the compose network).

#### Prerequisites

Docker Engine with BuildKit and Docker Compose 2.20.2 or newer.

#### Configuration

```bash
cp config/Example.pkl config/Config.pkl
```

Edit `config/Config.pkl` (it stays out of git). It must keep `amends "templates/TgDownloaderConfig.pkl"`. Set the token, bot name and admin user name as usual, plus these Docker values:

| Key | Value in Docker |
|---|---|
| `cookiesFromBrowser` | Remove it or set it to `null` (the Example uses `"firefox"`; the container has no browser) |
| `ytdlpExecutablePath` | `ytdlpExecutablePath = "/usr/local/bin/yt-dlp"` |
| `galleryDlExecutablePath` | `galleryDlExecutablePath = "/usr/local/bin/gallery-dl"` |
| `poTokenConfiguration` | `poTokenConfiguration { providerUrl = "http://pot-server:4416" }` |
| `workerCount` | At most 10 |
| `debug` | `debug = true` while testing (without it the app prints nothing but a panic) |
| `galleryFallback` | Keep the `config/Example.pkl` value (`true`); gallery-dl is installed in the image |
| `forceIPv4` | Keep the `config/Example.pkl` value (`true`) |

The compose file mounts `config/Config.pkl` into the container. Check the configuration without starting the bot:

```bash
docker compose run --rm --no-deps tg-downloader pkl eval config/Config.pkl
```

#### Start, logs, stop

```bash
# Build and start
docker compose up -d --build

# View logs
docker compose logs -f

# Stop
docker compose down
```

A wrong bot token makes the bot exit and restart repeatedly; look at the logs.

#### State

The compose project is named `tg-downloader-stack` (set at the top of `docker-compose.yml`), so the named volume on the host is `tg-downloader-stack_tg-downloader-data`. Inside the stack it is `tg-downloader-data`, mounted at `/app/data`. The SQLite database `database.db` (plus `database.db-wal` and `database.db-shm`, WAL mode) lives there and survives `docker compose down`; `docker compose down -v` deletes it.

#### Optional cookies

To pass cookies to yt-dlp, put a Netscape-format `cookies.txt` next to `docker-compose.yml` (it is ignored by git) and uncomment the mount of `./cookies.txt` at `/run/cookies/cookies.txt:ro` in `docker-compose.yml`. The entrypoint copies it to a writable temporary location because yt-dlp rewrites the file.

gallery-dl cookies belong in a `gallery-dl.conf` mounted at `/etc/gallery-dl.conf:ro`; the bot has no config key for them.

#### Linux hosts

The container runs as uid/gid `10001`. Files bind-mounted into the container (`config/Config.pkl`, `cookies.txt`) must be readable by that user, for example mode `0644`. A host directory used instead of the named volume for `/app/data` must be owned by `10001:10001`.

#### Multi-arch

The image supports arm64 and amd64. `docker compose build` builds natively on each host. From an Apple Silicon Mac an amd64 image can be cross-built (slower, the package steps are emulated):

```bash
docker buildx build --platform linux/amd64 -t tg-downloader:amd64 --load .
```

The separate tag `tg-downloader:amd64` keeps the native `tg-downloader:latest` image intact.

#### Refresh yt-dlp and gallery-dl

yt-dlp and gallery-dl are intentionally unpinned so that a rebuild picks up site fixes:

```bash
docker compose build --no-cache tg-downloader
```

#### Resource defaults

2 CPU cores and 2 GB memory limit, 0.5 cores and 256 MB reserved, 1 GB tmpfs for `/tmp`, read-only root filesystem, all capabilities dropped.

#### PO Token server security

`pot-server` is only on the compose network. Never add a host port mapping for it: see GHSA-qpv9-8xfj-xx9m; Docker can bypass local firewalls. The image is pinned by digest; bump the image tag and the `BGUTIL_VERSION` build argument together. In Docker the yt-dlp plugin reads the server address from `/etc/yt-dlp.conf` (`youtubepot-bgutilhttp:base_url=http://pot-server:4416`), see the PO Token section below. The Docker stack uses bgutil 2.0.2, while `install.sh` stays on 1.3.1.

## Bot Commands

### Group Chat
| Command | Description |
|---------|-------------|
| `/a` | Activate group for downloading |
| `/d` | Deactivate group |
| `/l <url>` | Download media from URL |
| `/i` | Show available commands |

### Direct Message (Admin)
| Command | Description |
|---------|-------------|
| `/a` | List all managed groups |
| `/d <group_id>` | Delete a group |
| `/l` | Show server load info |
| `/i` | Show available commands |

Commands are fully customizable in the Pkl configuration — the short forms above are defaults from `Example.pkl`.

## Supported Platforms

Out of the box, the bot supports:

- **Instagram** — Reels and Posts
- **TikTok** — Short links (`vt.tiktok.com`) and full URLs
- **YouTube** — Videos, Shorts, youtu.be and m.youtube.com links
- **Twitter/X** — Via `vxtwitter.com`, `x.com`, or `twitter.com`
- **Reddit** — With optional authentication for restricted content
- **Pinterest** — pin.it short links and /pin/ links (image pins via gallery-dl, video pins via yt-dlp)

Each platform has configurable format strategies (e.g., `best`, `best[height<=720]`, `worst`) that cascade on failure. Since the bot uses yt-dlp under the hood, any platform yt-dlp supports can be added by defining a new `supportedLinks` entry in the config.

## gallery-dl Fallback

[gallery-dl](https://github.com/mikf/gallery-dl) is an optional second download engine for multi-image posts. It is opt-in per link: set `galleryFallback = true` on a `supportedLinks` entry. The fallback runs only after every yt-dlp strategy for that link has failed.

The engine itself is enabled by the path key `galleryDlExecutablePath` in `commonDownloaderConfiguration`. A null or empty value disables the fallback. `install.sh` installs gallery-dl through pipx with yt-dlp injected, so gallery-dl can hand video items to yt-dlp:

```bash
pipx install gallery-dl && pipx inject gallery-dl yt-dlp
```

The fallback reuses the existing keys `cookiesFromBrowser`, `forceIPv4`, the sleep keys (`sleepInterval`, `maxSleepInterval`) and `maxFileSizeMB`. Files above the size limit are not sent.

Instagram and X may require a login. Cookies for those sites are configured in gallery-dl's own config (`~/.config/gallery-dl/config.json` or `/etc/gallery-dl.conf`); the bot has no cookies-file key for gallery-dl. Without them the gallery-dl attempt fails with an error for that link, and the bot keeps running.

## PO Token Server (YouTube)

YouTube may require Proof-of-Origin tokens for downloads from certain IPs. The bot integrates with [bgutil-ytdlp-pot-provider](https://github.com/Brainicism/bgutil-ytdlp-pot-provider) to handle this automatically.

- The yt-dlp plugin auto-discovers the server at `http://127.0.0.1:4416`
- The bot performs periodic TCP health checks and logs status changes
- If the PO Token server is unreachable, the bot continues operating — YouTube downloads may fail for some videos, but all other platforms work normally
- `install.sh` restricts TCP 4416 to loopback with a systemd drop-in (`/etc/systemd/system/pot-server.service.d/localhost-only.conf`, iptables/ip6tables rules tagged `pot-server-localhost-only`, Docker chains untouched); the bgutil 1.3.1 server otherwise binds all interfaces
- In Docker the yt-dlp plugin reaches the server through `/etc/yt-dlp.conf` (`youtubepot-bgutilhttp:base_url=http://pot-server:4416`); `providerUrl` is only used for the bot's TCP health check. Docker uses bgutil 2.0.2, while `install.sh` and `dev.sh` stay on 1.3.1 on purpose

Both `install.sh` and `dev.sh` set up the PO Token server automatically. For manual setup, see the [bgutil-ytdlp-pot-provider](https://github.com/Brainicism/bgutil-ytdlp-pot-provider) repo.

Configuration (optional — defaults work for standard setup):
```pkl
poTokenConfiguration {
    providerUrl = "http://127.0.0.1:4416"    // null or empty to disable
    healthCheckIntervalSeconds = 900           // 15 minutes
}
```

## Configuration

The bot uses [Apple Pkl](https://pkl-lang.org/) for type-safe configuration. Key configuration sections:

| Section | Purpose |
|---------|---------|
| `telegramConfiguration` | Bot token, name, update polling settings |
| `authConfiguration` | Admin user list |
| `commandConfiguration` | Command definitions, supported link patterns with format strategies and the per-link `galleryFallback` flag |
| `commonDownloaderConfiguration` | yt-dlp path, gallery-dl path (`galleryDlExecutablePath`), cookies, IPv4 forcing, sleep intervals, custom headers |
| `videoDownloaderConfiguration` | Output format, max file size, download/upload timeouts |
| `workerConfiguration` | Worker count, polling interval, max retries |
| `poTokenConfiguration` | PO Token server URL and health check interval |

See [Example.pkl](config/Example.pkl) for a complete reference.

## Dependencies

### Core
| Package | Version | Purpose |
|---------|---------|---------|
| [go-telegram-bot-api/v5](https://github.com/go-telegram-bot-api/telegram-bot-api) | v5.5.1 | Telegram Bot API client |
| [entgo.io/ent](https://entgo.io/) | v0.14.5 | ORM and database schema management |
| [go.uber.org/fx](https://uber-go.github.io/fx/) | v1.24.0 | Dependency injection framework |
| [apple/pkl-go](https://github.com/apple/pkl-go) | v0.12.1 | Type-safe configuration management |
| [mattn/go-sqlite3](https://github.com/mattn/go-sqlite3) | v1.14.17 | SQLite database driver |

### Media Processing
| Package | Version | Purpose |
|---------|---------|---------|
| [lrstanley/go-ytdlp](https://github.com/lrstanley/go-ytdlp) | v1.2.4 | Go wrapper for yt-dlp |

### System Monitoring
| Package | Version | Purpose |
|---------|---------|---------|
| [shirou/gopsutil/v3](https://github.com/shirou/gopsutil) | v3.24.5 | System and process utilities |

## License

This code is licensed under the MIT license.

Even if basically the only thing this bot does is automatically downloading media from links, so there's not that big of a risk, I don't claim any responsibilities at all for the usage of this bot and the eventual consequences.
