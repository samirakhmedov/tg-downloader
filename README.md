<img src="docs/assets/logo.svg" alt="tg-downloader logo" width="128">

# tg-downloader

tg-downloader is a Telegram bot that downloads media from supported links sent in chats. It downloads with yt-dlp and falls back to gallery-dl when every yt-dlp strategy fails. It also answers inline queries for admins.

## Features

- Downloads videos and photos from links of the five supported platforms.
- Sends multi-item posts as albums.
- Downloads with yt-dlp and falls back to gallery-dl.
- Tries format strategies per link.
- Manages groups with admin commands.
- Inline mode for admins, with a 30-day media cache.
- Configuration in Pkl.
- Docker stack that includes the PO token server.

## Quick start (Docker)

Prerequisites: Docker Engine with BuildKit and Compose 2.20.2 or newer.

```sh
cp config/Example.pkl config/Config.pkl
docker compose up -d --build
docker compose logs -f
```

Edit `config/Config.pkl` first (values: [Docker values](docs/configuration.md#docker-values); full procedure: [deployment](docs/deployment.md)).

## Supported platforms

- Instagram
- TikTok
- YouTube
- Twitter/X
- Pinterest

Per-platform behaviour is described in [commands](docs/commands.md).

## Documentation

- [Configuration](docs/configuration.md): keys, Docker values, secrets and inline mode setup.
- [Deployment](docs/deployment.md): running the Docker stack and deploying it on a VPS.
- [Commands](docs/commands.md): bot commands, download flow and inline mode.
- [Architecture](docs/architecture.md): layers, data model and local development.

## License

This project is licensed under the [MIT license](LICENSE).

The bot only downloads media from links, but I take no responsibility for how it is used or for the consequences of using it.
