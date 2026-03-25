#!/bin/bash
set -euo pipefail

# chromedp/headless-shell must be running before we start the application
export CHROME_DEVTOOLS_URL="${CHROME_DEVTOOLS_URL:-http://127.0.0.1:9222/}"
chrome_http="http://127.0.0.1:9222"

# Start headless-shell in the background
# Redirect stderr to /dev/null to suppress benign Chromium warnings
/headless-shell/headless-shell \
    --no-sandbox \
    --disable-dev-shm-usage \
    --disable-gpu \
    --disable-software-rasterizer \
    --disable-extensions \
    --disable-notifications \
    --disable-infobars \
    --disable-popup-blocking \
    --disable-translate \
    --disable-background-networking \
    --disable-background-timer-throttling \
    --disable-breakpad \
    --disable-component-extensions-with-background-pages \
    --disable-ipc-flooding-protection \
    --disable-renderer-backgrounding \
    --disable-shared-workers \
    --enable-features=NetworkService,NetworkServiceInProcess \
    --force-color-profile=srgb \
    --metrics-recording-only \
    --no-first-run \
    --safebrowsing-disable-auto-update \
    --password-store=basic \
    --use-mock-keychain \
    --remote-debugging-address=0.0.0.0 \
    --remote-debugging-port=9222 \
    --allow-file-access-from-files \
    2>/dev/null &

# Wait for headless-shell to be ready
ready=0
for _ in $(seq 1 200); do
    if curl -sf "${chrome_http}/json/version" >/dev/null; then
        ready=1
        break
    fi
    sleep 0.1
done

if [ "$ready" != 1 ]; then
    echo "headless-shell did not open DevTools on ${chrome_http}" >&2
    exit 1
fi

# Start the application
exec /usr/local/bin/mini-gotenberg