#!/bin/sh
set -eu

: "${MODEL_ID:?MODEL_ID must be set}"

args="$MODEL_ID --repo-type ${REPO_TYPE:-model}"
[ -n "${REVISION:-}" ] && args="$args --revision $REVISION"
[ -n "${LOCAL_DIR:-}" ] && args="$args --local-dir $LOCAL_DIR"

# INCLUDE/EXCLUDE are comma separated globs
set -f
if [ -n "${INCLUDE:-}" ]; then
  IFS=','; for p in $INCLUDE; do args="$args --include $p"; done; unset IFS
fi
if [ -n "${EXCLUDE:-}" ]; then
  IFS=','; for p in $EXCLUDE; do args="$args --exclude $p"; done; unset IFS
fi

echo "Downloading: $args"
# shellcheck disable=SC2086
hf download $args
echo "Download complete"
du -sh "${LOCAL_DIR:-/data}" 2>/dev/null || true

# Upload to S3 when configured (S3_BUCKET_NAME set)
if [ -n "${S3_BUCKET_NAME:-}" ]; then
  : "${LOCAL_DIR:?LOCAL_DIR must be set to upload to S3}"
  : "${S3_ENDPOINT_URL:?S3_ENDPOINT_URL must be set}"
  dest="s3://${S3_BUCKET_NAME}/${S3_PATH:-}"
  extra=""
  [ "${S3_DELETE:-false}" = "true" ] && extra="--delete"
  echo "Uploading $LOCAL_DIR to $dest"
  # S3_CLI_ARGS is intentionally unquoted (may hold --no-verify-ssl)
  # shellcheck disable=SC2086
  aws ${S3_CLI_ARGS:-} --endpoint-url "$S3_ENDPOINT_URL" s3 sync "$LOCAL_DIR" "$dest" \
    --exclude ".cache/*" $extra
  echo "Upload complete"
fi
