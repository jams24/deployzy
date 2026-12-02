#!/bin/sh
# Run on the primary host: builds the image the "agents" sandbox runs.
set -e
cd "$(dirname "$0")"
docker build --pull -t deployzy/sandbox-agents:1 .
docker image prune -f >/dev/null
