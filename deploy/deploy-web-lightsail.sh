#!/usr/bin/env bash
# deploy/deploy-web-lightsail.sh <dist-dir> — copy a website build to the
# Lightsail box, where the front proxy (deploy/Caddyfile) serves it for
# nexus.pratyushes.dev. Interim until CloudFront; S3 keeps getting every build
# too (deploy/deploy-frontend.sh), so switching back is a DNS change.
#
# Each build lands in web/releases/<sha>; web/current is a relative symlink
# swapped atomically, so visitors never see a half-copied site. The three
# newest releases are kept.
#
#   LIGHTSAIL_HOST / LIGHTSAIL_USER / LIGHTSAIL_KEY   as deploy-lightsail.sh
#   WEB_RELEASE                                       name (default: GITHUB_SHA or a timestamp)
set -euo pipefail

DIST="${1:?usage: deploy-web-lightsail.sh <dist-dir>}"
[ -f "$DIST/index.html" ] && [ -f "$DIST/spa.html" ] || { echo "$DIST is not a frontend build (index.html/spa.html missing)" >&2; exit 1; }

HOST="${LIGHTSAIL_HOST:-13.205.221.207}"
USER_="${LIGHTSAIL_USER:-ubuntu}"
KEY="${LIGHTSAIL_KEY:-$HOME/.ssh/central-memory-key.pem}"
RELEASE="${WEB_RELEASE:-${GITHUB_SHA:-$(date -u +%Y%m%d%H%M%S)}}"
[[ "$RELEASE" =~ ^[A-Za-z0-9._-]+$ ]] || { echo "bad release name: $RELEASE" >&2; exit 1; }

SSH=(ssh -i "$KEY" -o StrictHostKeyChecking=no -o BatchMode=yes "$USER_@$HOST")

echo "==> Copying $DIST to $HOST as web release $RELEASE ..."
tar -C "$DIST" -czf - . | timeout 300 "${SSH[@]}" "set -euo pipefail
  web=/opt/central-memory/web
  rel=\$web/releases/$RELEASE
  rm -rf \"\$rel.tmp\"
  mkdir -p \"\$rel.tmp\"
  tar -xzf - -C \"\$rel.tmp\"
  rm -rf \"\$rel\"
  mv \"\$rel.tmp\" \"\$rel\"
  ln -sfn releases/$RELEASE \"\$web/current.tmp\"
  mv -Tf \"\$web/current.tmp\" \"\$web/current\"
  ls -1dt \"\$web\"/releases/*/ | tail -n +4 | xargs -r rm -rf --
  echo \"current -> \$(readlink \"\$web/current\")\"
  code=\$(curl -sk -o /dev/null -w '%{http_code}' --max-time 5 --resolve nexus.pratyushes.dev:443:127.0.0.1 https://nexus.pratyushes.dev/ || true)
  echo \"local https://nexus.pratyushes.dev/ -> \$code\""
echo "==> Web release $RELEASE is live on the box"
