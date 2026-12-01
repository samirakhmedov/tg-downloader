# Commands

The tables below mirror `config/Example.pkl`. The "Pkl key" column shows the exact key spelling used under the command configuration, and the "Access level" column shows the configured `accessLevel` value (`user` or `admin`).

Commands are scoped by chat type. The menu shown in a direct chat differs from the menu shown in a group chat, and commands with the `admin` level are hidden from non-administrators in the menu.

## Direct chat

| Command | Pkl key | Menu scope | Access level | What it does |
|---|---|---|---|---|
| `/i` | `getBotCommands` | direct menu | `user` | Lists the commands available in this chat. |
| `/l` | `getServerLoad` | direct menu | `admin` | Shows the current server load. |
| `/a` | `getAllGroups` | direct menu | `admin` | Lists the groups the administrator has activated. |
| `/d <group id>` | `deleteGroup` | direct menu | `admin` | Deletes the group with the given numeric group id. |
| `/start` | `start` | not in the menu | `user` | Answers with the direct command list. |

Non-administrators who send an `admin` command in a direct chat get an "Only admins can ..." message.

## Group chat

| Command | Pkl key | Menu scope | Access level | What it does |
|---|---|---|---|---|
| `/a` | `activateGroup` | group menu | `user` | Activates the group so that links are downloaded. Only administrators succeed (checked at run time). |
| `/d` | `deactivateGroup` | group menu | `user` | Deactivates the group. Only administrators succeed (checked at run time). |
| `/i` | `getBotCommands` | group menu | `user` | Lists the commands available in this chat. |
| `/l <link>` | `loadResource` | group menu | `user` | Downloads the link and posts the media in the group. |

In `config/Example.pkl` the group `/a` and `/d` commands carry the `user` level, but the bot checks the sender at run time and refuses anyone who is not an administrator.

## Downloading links

- `/l <link>` downloads the given link.
- `/l` sent as a reply to a message that contains a link downloads that link.
- In an activated group, a plain supported link posted without any command is downloaded as well.
- In a group that has not been activated, the bot answers with an error asking an administrator to run `/a` first.
- Links that match no supported platform are ignored silently.

## Supported platforms

The bot recognises links from these platforms, as configured under `supportedLinks`:

- Instagram
- TikTok
- TikTok Full
- YouTube
- Twitter/X
- Pinterest

## gallery-dl fallback

For platforms that have `galleryFallback` enabled (Instagram, TikTok, TikTok Full, Twitter/X and Pinterest; YouTube has none), the bot can try gallery-dl as a last resort. It runs only after every yt-dlp strategy has failed or produced nothing. It never runs after an oversize result, and it runs only when `galleryDlExecutablePath` is set to a non-empty value in the configuration.

## Inline mode

Inline mode lets you type the bot name in any chat and pick a downloaded video or photo from the result list.

- Administrators only: the user must be an administrator listed in the configuration (the username match is case-insensitive). Everyone else gets no results and no error text.
- The query is the bot name plus exactly one supported link and nothing else.
- Only a single video or photo can be sent inline. Anything else gives the message "Only a single video or photo can be sent inline."
- A link that was downloaded before and whose cache row is not older than 30 days is offered directly as a cached video or photo, with no new download.
- On a miss, or when the cached row is older than 30 days, the result is a "Downloading..." placeholder. After you pick it, the bot downloads the media, uploads it to the cache chat and edits the inline message into the media. If the download fails, the message is edited into an error text.
- A missing `cacheChatId` in the configuration, or an unsupported link, also gives no results and no error text.

The cache chat and the BotFather setup are described in the section "Inline mode and BotFather setup" of `docs/configuration.md`.
