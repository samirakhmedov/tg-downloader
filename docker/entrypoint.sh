#!/bin/sh
set -eu

# The bot resolves "config/Config.pkl" and "database.db" relative to its working
# directory. /app/data is the persistent volume, so link the config dir into it.
ln -sfn /app/config /app/data/config

# yt-dlp rewrites the cookie file on exit, so a read-only mount must be copied first.
if [ -s /run/cookies/cookies.txt ]; then
  umask 077
  mkdir -p "${XDG_CONFIG_HOME}/yt-dlp"
  cp /run/cookies/cookies.txt /tmp/yt-dlp-cookies.txt
  printf '%s\n' '--cookies /tmp/yt-dlp-cookies.txt' > "${XDG_CONFIG_HOME}/yt-dlp/config"
fi

exec "$@"
