# Deployment

This page shows how to run the Docker stack of tg-downloader on a host, deploy it on a VPS under `/opt/tg-downloader`, move over from the retired installer-based setup, and operate the weekly rebuild and the daily backup.

## Overview and prerequisites

The stack is defined by [docker-compose.yml](../docker-compose.yml) and the [Dockerfile](../Dockerfile). Compose uses the explicit project name `tg-downloader-stack` and starts two services:

- `tg-downloader` is the bot. It runs as the image user `app` (uid and gid 10001).
- `pot-server` is the proof-of-origin token provider for yt-dlp. Its port is open on the compose network only and is never published to the host.

Both services use `restart: unless-stopped`, so the stack comes back after a reboot of the host once the Docker service starts.

Prerequisites:

- Docker Engine with BuildKit.
- Compose 2.20.2 or newer, because the compose file uses `depends_on.required`.
- On a VPS, Docker must start at boot: `systemctl is-enabled docker` prints `enabled`.
- A bot token and the other Docker values described in [Docker values](configuration.md#docker-values).

## Quick start on a host

1. Copy the sample config and edit it:

   ```bash
   cp config/Example.pkl config/Config.pkl
   ```

   Set the bot token, the admin user name and the bot name, and change the executable paths and `providerUrl` to the values listed in [Docker values](configuration.md#docker-values). The table lives there only.

2. Validate the config without printing it:

   ```bash
   docker compose run --rm --no-deps tg-downloader pkl eval config/Config.pkl > /dev/null
   ```

   The redirect to `/dev/null` matters: without it `pkl eval` prints the whole config including the bot token.

3. Build the image and start the stack:

   ```bash
   docker compose up -d --build
   ```

4. Follow the logs and stop the stack when you are done:

   ```bash
   docker compose logs -f
   docker compose down
   ```

`docker compose down -v` also deletes the data volume `tg-downloader-data` and with it the database. Use it only when you want to start from nothing.

## Deploying on the VPS

The VPS keeps the repository in `/opt/tg-downloader`. The timer scripts and the unit files of this page expect exactly this directory.

1. Clone the repository into `/opt/tg-downloader`. The directory is owned by `root:root` with mode `0755`.
2. Place the config at `config/Config.pkl` inside it and give it to the image user, who is uid and gid 10001 (the user `app`):

   ```bash
   chown 10001:10001 config/Config.pkl
   chmod 0400 config/Config.pkl
   ```

   The file is bind-mounted read-only at `/app/config/Config.pkl`. It never goes into git and never into the image.
3. Compose names the project `tg-downloader-stack`. The data volume key is `tg-downloader-data`, mounted at `/app/data`, and its real name on the host is `tg-downloader-stack_tg-downloader-data`.
4. Start the stack for the first time:

   ```bash
   docker compose up -d --build
   ```

If you migrate from the old installer-based setup, skip this first start and follow the next section.

The restart policy brings the containers back after a reboot, as long as Docker itself starts at boot.

## Migrating from the old installer-based setup

The old setup ran the bot and the token provider as two systemd units, `tg-downloader.service` and `pot-server.service`, with the database file next to the program. In the commands below `<old-install-dir>` stands for the directory of that old installation. Replace it with the real path on your host.

Work in `/opt/tg-downloader` as root, in this order:

1. Edit the old config to the Docker values from [Docker values](configuration.md#docker-values) and place it as `config/Config.pkl`, with the owner and mode from the previous section.
2. Build the image without starting anything:

   ```bash
   docker compose build
   ```

3. The new stack must not be running. If you already ran the first start of the previous section, bring it down, so that no process holds the volume open and only one process polls the bot token:

   ```bash
   docker compose down
   ```

4. Stop the old units first, so only one process polls the bot, and check that both are inactive:

   ```bash
   systemctl stop tg-downloader.service pot-server.service
   systemctl is-active tg-downloader.service pot-server.service
   ```

   Both lines of the second command must print `inactive`.
5. Copy `database.db` into the volume as uid 10001, which also removes stale `database.db-wal` and `database.db-shm` files of the volume:

   ```bash
   docker compose run --rm --no-deps -T tg-downloader sh -c 'rm -f /app/data/database.db-wal /app/data/database.db-shm && cat > /app/data/database.db' < <old-install-dir>/database.db
   ```

   Then copy `database.db-wal` and `database.db-shm`, but only if these files exist in `<old-install-dir>`:

   ```bash
   docker compose run --rm --no-deps -T tg-downloader sh -c 'cat > /app/data/database.db-wal' < <old-install-dir>/database.db-wal
   docker compose run --rm --no-deps -T tg-downloader sh -c 'cat > /app/data/database.db-shm' < <old-install-dir>/database.db-shm
   ```

6. Start the stack on the copied data:

   ```bash
   docker compose up -d
   ```

7. Compare the number of rows in the `db_groups` table on both sides. On the old side:

   ```bash
   python3 -c "import sqlite3; print(sqlite3.connect('<old-install-dir>/database.db').execute('select count(*) from db_groups').fetchone())"
   ```

   On the new side:

   ```bash
   docker compose exec tg-downloader python3 -c "import sqlite3; print(sqlite3.connect('/app/data/database.db').execute('select count(*) from db_groups').fetchone())"
   ```

   The two numbers must be equal.

Rollback: bring the new stack down and start the old units again.

```bash
docker compose down
systemctl start tg-downloader.service pot-server.service
```

The old units stay stopped but present until the owner confirms that the new stack served real traffic. This page has no removal steps for the old installation.

## Build, update and logs

Manual update: pull the repository, then rebuild and restart.

```bash
git pull
docker compose up -d --build
docker image prune -f
```

The last line is optional; it drops dangling images. The weekly rebuild script described below does not run `git pull`, so it refreshes the tools inside the image from the code that is already checked out.

Logs:

```bash
docker compose logs -f
docker compose logs --tail=100 tg-downloader
```

Both services write JSON logs that rotate by size. The bot keeps 3 files of 10m each (`max-size: "10m"`, `max-file: "3"`), `pot-server` keeps 3 files of 5m each (`max-size: "5m"`, `max-file: "3"`).

Health of the containers:

```bash
docker compose ps
```

## Timers

Two systemd timers keep the stack fresh and the data safe. Unit files are in [deploy/systemd](../deploy/systemd/tg-downloader-rebuild.timer) and the sources of the scripts are in [deploy/bin](../deploy/bin/tg-downloader-rebuild).

| timer | schedule | service | script |
|---|---|---|---|
| `tg-downloader-rebuild.timer` | `Sunday` `03:00 UTC` (`OnCalendar=Sun *-*-* 03:00:00 UTC`) | `tg-downloader-rebuild.service` | `/usr/local/sbin/tg-downloader-rebuild` |
| `tg-downloader-backup.timer` | daily `02:30 UTC` (`OnCalendar=*-*-* 02:30:00 UTC`) | `tg-downloader-backup.service` | `/usr/local/sbin/tg-downloader-backup` |

Both timers set `Persistent=true`, so a run missed while the host was off happens at the next boot. Both services are `Type=oneshot`.

Files in the repository:

- [tg-downloader-rebuild.service](../deploy/systemd/tg-downloader-rebuild.service) and [tg-downloader-rebuild.timer](../deploy/systemd/tg-downloader-rebuild.timer)
- [tg-downloader-backup.service](../deploy/systemd/tg-downloader-backup.service) and [tg-downloader-backup.timer](../deploy/systemd/tg-downloader-backup.timer)
- [tg-downloader-rebuild](../deploy/bin/tg-downloader-rebuild) and [tg-downloader-backup](../deploy/bin/tg-downloader-backup)

The rebuild script changes into `/opt/tg-downloader` and runs three steps in order: `docker compose build --pull --no-cache tg-downloader`, then `docker compose up -d`, then `docker image prune -f`. A failed build stops the script before `up`, so the running stack stays untouched. The script does not run `git pull`.

Install the scripts and the units in `/opt/tg-downloader`, as root or with `sudo`. The scripts go to `/usr/local/sbin/` (`root:root`, `0755`) and the unit files go to `/etc/systemd/system/` (`root:root`, `0644`):

```bash
install -m 0755 -o root -g root deploy/bin/tg-downloader-rebuild deploy/bin/tg-downloader-backup /usr/local/sbin/
install -m 0644 -o root -g root deploy/systemd/tg-downloader-rebuild.service deploy/systemd/tg-downloader-rebuild.timer deploy/systemd/tg-downloader-backup.service deploy/systemd/tg-downloader-backup.timer /etc/systemd/system/
systemctl daemon-reload
systemctl enable --now tg-downloader-rebuild.timer tg-downloader-backup.timer
systemctl list-timers 'tg-downloader-*'
```

Read the results:

```bash
systemctl status tg-downloader-rebuild.service
journalctl -u tg-downloader-rebuild.service
journalctl -u tg-downloader-backup.service
```

Start a run by hand without waiting for the timer:

```bash
systemctl start tg-downloader-rebuild.service
systemctl start tg-downloader-backup.service
```

## Backups and restore

The backup script writes into `/var/backups/tg-downloader`. The directory has mode `0700`. Each file is named `database-<yyyymmddThhmmssZ>.db` (UTC time) and has mode `0600`. After a successful run the script keeps the newest 14 files and removes older ones.

Method: the script runs `docker compose exec -T --user 10001:10001 tg-downloader python3 -I -c ...` inside the running container. The snippet copies `/app/data/database.db` with the SQLite online backup API, runs `PRAGMA integrity_check` on the copy and streams it to the host. Any result other than `ok` fails the run and leaves no file. Because the copy happens inside the container as uid 10001, no root-owned `-wal` or `-shm` file appears in the volume, and the host needs neither a `sqlite3` binary nor a file copy out of the container.

When `tg-downloader` is not running, the run prints `tg-downloader-backup: skipped, container tg-downloader is not running`, writes no file, prunes nothing and exits 0. The failure messages are `integrity_check failed` (with the result) and `empty backup stream`; both exit with code 1 and leave no partial file.

Verify a backup file on the host. The command prints `ok` for a healthy file:

```bash
python3 -I -c "import sqlite3,sys; print(sqlite3.connect('file:'+sys.argv[1]+'?mode=ro', uri=True).execute('pragma integrity_check').fetchone()[0])" <file>
```

Restore:

1. Pick a file in `/var/backups/tg-downloader` and verify it with the command above.
2. Stop the bot:

   ```bash
   docker compose stop tg-downloader
   ```

3. Write the file into the volume as uid 10001. The same command removes stale `-wal` and `-shm` files:

   ```bash
   docker compose run --rm --no-deps -T tg-downloader sh -c 'rm -f /app/data/database.db-wal /app/data/database.db-shm && cat > /app/data/database.db' < /var/backups/tg-downloader/database-<timestamp>.db
   ```

4. Start the stack:

   ```bash
   docker compose up -d
   ```

5. Check the `db_groups` row count as in the migration section.

## Local development note

[dev.sh](../dev.sh) is a Homebrew based script for local development on macOS. `dev.sh` is for local macOS development and is not a deployment path.

## Post-deploy: Inline mode and BotFather setup

When the stack runs, finish the bot side in BotFather by following [Inline mode and BotFather setup](configuration.md#inline-mode-and-botfather-setup).
