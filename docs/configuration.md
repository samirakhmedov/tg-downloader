# Configuration

The bot reads one Pkl file, `config/Config.pkl`, relative to its working directory. The file must start with this line so that Pkl applies the template:

```pkl
amends "templates/TgDownloaderConfig.pkl"
```

The file is loaded once at start (`core.DownloaderConfigPath`); a load error is fatal. After every edit, restart the bot. Pkl validates all types and constraints when the file is evaluated, so a wrong value stops the bot at start with a message that names the key.

Sample values for every key are in [Example.pkl](../config/Example.pkl). The authority for key names, types and constraints is the [template](../config/templates/TgDownloaderConfig.pkl). The numbers that appear in template comments, such as "default 300", are hints only and are not enforced defaults. Only `galleryFallback` has a default in the template (false); every other key that does not end with a question mark must be set.

The database is the file `database.db` in the working directory (SQLite in WAL mode), not an in-memory one.

## Keys

### telegramConfiguration

| key | type and constraint | meaning |
|---|---|---|
| `telegramConfiguration` | block | Telegram Bot API settings. |
| `tgBotApiKey` | String; checked by the template against the pattern `^[0-9]{8,10}:[a-zA-Z0-9_-]{35}$`; empty is rejected | Bot token from BotFather, in the shape `<bot_id>:<auth_token>`. |
| `updateTimeout` | Int, greater than -1 | Polling timeout in seconds; 0 means no timeout. Higher values reduce API calls but raise response latency. |
| `updateOffset` | Int | Offset of the first update the bot asks for when it polls. |
| `updateLimit` | Int, 1 to 100 | Maximum number of updates fetched in one polling request. |
| `botName` | String, non-empty | Bot username without the `@` sign, used to handle commands that carry a bot name suffix. |
| `cacheChatId` | Int, not 0, nullable | Id of the private cache group used for media caching. Leave it unset to disable inline mode. A basic group id is a short negative number; a supergroup id begins with the `-100` prefix. Zero is rejected. See the last section. |

### authConfiguration

| key | type and constraint | meaning |
|---|---|---|
| `authConfiguration` | block | Authorization settings. |
| `admininstrators` | Listing, non-empty | Administrators of the bot. The spelling with three letter i characters is the real key name and must be kept exactly. |
| `userName` | String, non-empty | Telegram username of one administrator, without `@`. The match is case-insensitive and trims spaces. User names are not secrets. |

### commandConfiguration

| key | type and constraint | meaning |
|---|---|---|
| `commandConfiguration` | block | Bot commands and supported links. |
| `commands` | Mapping from String to Command | Semantic command names (for example `activateGroup`) mapped to their definitions. |
| `command` | String, non-empty | Command text, for example `/start`. |
| `description` | String, non-empty | What the command does, shown in the command menu. |
| `accessLevel` | `"user"` or `"admin"` | Access level required to run the command. |
| `supportedLinks` | Listing, non-empty | Link patterns the bot accepts. |
| `name` | String, non-empty | Human-readable name of a platform or of a format strategy, used in messages and logs. |
| `pattern` | String, non-empty | Regular expression that matches the URLs of the platform. |
| `example` | String, non-empty | Example URL shown to users. |
| `strategies` | Listing, non-empty | Ordered format strategy chain for the platform; the first strategy that succeeds wins. |
| `format` | String, non-empty | yt-dlp format selector of one strategy. |
| `extractorArgs` | Listing of String | Extractor arguments, set per platform in a link pattern and also globally in `commonDownloaderConfiguration`, for example `tiktok:api_hostname=<host>`. |
| `username` | String, nullable | Username for site authentication, passed to yt-dlp as `--username`. |
| `password` | String, nullable | Password for site authentication, passed to yt-dlp as `--password`. Treat it as a secret. |
| `galleryFallback` | Boolean, default false | Use gallery-dl when every yt-dlp strategy fails. Needs `galleryDlExecutablePath`. |

### commonDownloaderConfiguration

| key | type and constraint | meaning |
|---|---|---|
| `commonDownloaderConfiguration` | block | Settings shared by all downloads. |
| `ytdlpExecutablePath` | String, non-empty | Path to the yt-dlp executable. |
| `galleryDlExecutablePath` | String, nullable | Path to the gallery-dl executable. Null or empty disables the gallery-dl fallback. |
| `cookiesFromBrowser` | String, nullable | Browser to extract cookies from, for example `firefox`. Empty or unset means no cookie extraction. |
| `forceIPv4` | Boolean | Force IPv4 connections to avoid IPv6 connectivity problems. |
| `sleepInterval` | Float, 0 or more | Sleep in seconds between downloads to avoid rate limiting. 0 means no sleep. |
| `maxSleepInterval` | Float, 0 or more | Upper bound in seconds for the random sleep. The sleep is applied only when `sleepInterval` is greater than 0 and `maxSleepInterval` is at least `sleepInterval`. |
| `customHeaders` | Listing of String | Extra HTTP headers as `Name:value` strings, for example `Referer:https://example.com`. |

### videoDownloaderConfiguration

| key | type and constraint | meaning |
|---|---|---|
| `videoDownloaderConfiguration` | block | Video download and upload limits. |
| `outputFormat` | String, non-empty | Output container, for example `mp4`. |
| `maxFileSizeMB` | Int, greater than 0 | Maximum file size in MB for uploads. It also caps inline uploads, see the last section. |
| `downloadTimeoutSeconds` | Int, greater than 0 | Timeout in seconds for the yt-dlp download subprocess. |
| `uploadTimeoutSeconds` | Int, greater than 0 | Timeout in seconds for the Telegram upload. |

### workerConfiguration

| key | type and constraint | meaning |
|---|---|---|
| `workerConfiguration` | block | Worker pool settings. |
| `workerCount` | Int, 1 to 10 | Number of workers that process downloads concurrently. |
| `taskPollingInterval` | Int, greater than 0 | Interval in seconds for polling tasks from the database. |
| `maxRetries` | Int, 0 or more | Maximum number of retries for a failed download. |

### poTokenConfiguration

| key | type and constraint | meaning |
|---|---|---|
| `poTokenConfiguration` | block | Health checking of the YouTube PO Token server. |
| `providerUrl` | String, nullable | URL of the bgutil PO Token server. Null or empty disables the health check. This is a health check only; the yt-dlp plugin is pointed at the server separately. |
| `healthCheckIntervalSeconds` | Int, greater than 0 | Interval in seconds between periodic health re-checks. |

### Top level

| key | type and constraint | meaning |
|---|---|---|
| `debug` | Boolean | Verbose logs, Telegram Bot API debug output and Ent query debug output. |

## Docker values

The image does not match the sample values of [Example.pkl](../config/Example.pkl). Change these keys when you run the stack of [docker-compose.yml](../docker-compose.yml):

| key | Docker value | reason |
|---|---|---|
| `ytdlpExecutablePath` | `/usr/local/bin/yt-dlp` | In the [Dockerfile](../Dockerfile) this is a symlink to `/opt/venv/bin/yt-dlp`. |
| `galleryDlExecutablePath` | `/usr/local/bin/gallery-dl` | Location of gallery-dl in the image. |
| `providerUrl` | `http://pot-server:4416` | The compose service `pot-server`. The port is open on the compose network only and is never published to the host. The yt-dlp system config in [yt-dlp.conf](../docker/yt-dlp.conf) points the plugin at the same address. |
| `cookiesFromBrowser` | left unset | Delete the `firefox` line copied from the example; the image contains no browser. Use a cookies file instead. |

Further facts about the container:

- `./config/Config.pkl` is mounted read-only at `/app/config/Config.pkl`. The templates ship inside the image at `/app/config/templates/`, so the `amends` line resolves.
- An optional `./cookies.txt` is mounted read-only at `/run/cookies/cookies.txt`. The line is commented out in [docker-compose.yml](../docker-compose.yml); enable it to give yt-dlp cookies in place of browser cookies.
- The data volume `tg-downloader-data` is mounted at `/app/data`, which is the working directory and holds `database.db`.
- Config changes need a restart: `docker compose restart tg-downloader`. The compose services are only `tg-downloader` and `pot-server`.
- A wrong token makes the bot exit at start, and the restart policy of compose then starts it again and again. Fix the token in `config/Config.pkl` and restart.

Host steps such as service timers and backups are described in `deployment.md`.

## Secrets handling

- The bot token lives only in `config/Config.pkl`. That file, `cookies.txt` and `database.db` are gitignored.
- `config/Config.pkl`, `cookies.txt`, `.env*`, `*.pem`, `*.key` and `*.db` are excluded from the Docker build context, so they never end up in an image.
- The container runs as uid and gid 10001. The recommended owner of `config/Config.pkl` on the host is uid 10001 with mode `0400` or `0440`.
- The bot masks the token in the logs it writes to stderr. Do not rely on that for anything you copy by hand.
- Never paste a token or the cache chat id into issues, chat messages or logs.
- A leaked token is revoked with the BotFather revoke command; then put the new token into `config/Config.pkl` and restart.
- `cookies.txt` is a secret too, because it carries logged-in sessions.
- The `userName` values under `admininstrators` are not secrets.

## Inline mode and BotFather setup

Inline mode lets an administrator type the bot name and a link in any chat and receive the video or photo from the result list. The bot stores every uploaded file in a private cache group, so a link that was downloaded once is answered at once from the stored Telegram file.

**Setup steps**

1. Create a private group that contains only the bot and the owner, and add the bot to it.
2. Read the negative id of the group. Two neutral ways exist:
   - Stop the bot for a moment, post `/start@<botName>` in the group, call the Bot API method `getUpdates` and read `message.chat.id` from the answer. The token is part of the request URL, so the call ends up in shell history; clear that history entry afterwards. Start the bot again when you are done.
   - Read the id from a Telegram client that shows chat ids.
3. Set `cacheChatId` under `telegramConfiguration` in `config/Config.pkl` to that id, then restart the bot. A supergroup id begins with the `-100` prefix; a basic group id is a short negative number. Write the id exactly as you read it.
4. In BotFather send `/setinline`, choose the bot and set a short input hint, for example "Paste a supported link". This hint is shown in the input field and is a different text from the in-chat message `⏳ Downloading...`.
5. In BotFather send `/setinlinefeedback`, choose the bot and choose `Enabled`, so that the bot receives every chosen result. Without it the placeholder is never replaced, because the bot needs the `chosen_inline_result` update.
6. In BotFather send `/setuserpic`, choose the bot and send `docs/assets/logo.png` as a photo. Send the PNG as a photo, not the SVG.

If the group migrates to a supergroup, its chat id changes: update `cacheChatId` and restart the bot.

The BotFather commands and the live inline check with the admin account are steps for the owner; the bot cannot do them for you. Background on the commands: https://core.telegram.org/bots/inline.

**Limits**

- Admin only. The user needs a Telegram username that matches an `admininstrators` `userName`; anybody else gets an empty answer.
- The query must be exactly one supported link.
- A cache miss is answered with an article titled `Download` and the text `⏳ Downloading...`; the download starts after the user picks it.
- A cached link is answered at once with the stored file and no download.
- One single video or one single photo only. Albums are not supported inline and give `Only a single video or photo can be sent inline.`
- The size cap is the smaller of 50 MB and `maxFileSizeMB`. A larger file gives `The file is too large to send.`
- A stored file older than 30 days counts as a miss and is downloaded again.
- The queue holds 16 jobs, and requests for the same link merge into one job.
- Jobs live in memory, so a restart loses a queued or running job and the placeholder stays.
- Inline mode is off while `cacheChatId` is unset.

**Troubleshooting**

- No inline results: `cacheChatId` is unset, the user is not an administrator, the user has no Telegram username, the link is not supported or the query has extra words, or `/setinline` was not set. Fix the matching item and restart if you changed the config.
- The placeholder is never replaced: `/setinlinefeedback` is not `Enabled`, the bot restarted during the download, or the bot is not in the cache group. Enable feedback, add the bot to the group and send the link again.
- `Upload failed. Please try again later.`: the bot is not in the cache group, or `cacheChatId` is wrong or outdated after a migration. Check the id and the membership.
- `❌ Could not attach the media. Send the link again.`: Telegram refused to edit the inline message. Send the link again.
- `The file is too large to send.`: the file is over the cap. Raise `maxFileSizeMB` up to the 50 MB limit or use another link.

For host steps, see `deployment.md`.
