#!/bin/sh
# When ./audio_files does not exist, Docker creates it as root and nginx cannot
# write to it. This runs as root on every start, before nginx.
set -e

chown -Rh nginx:nginx /usr/share/nginx/html/audio_files
