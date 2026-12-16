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

# Best-effort expected size in GB (honours revision and include/exclude globs)
total_gb=$(python3 - <<'PY' 2>/dev/null || true
import os
from fnmatch import fnmatch
from huggingface_hub import HfApi
split = lambda v: [p for p in os.environ.get(v, "").split(",") if p]
inc, exc = split("INCLUDE"), split("EXCLUDE")
info = HfApi().repo_info(os.environ["MODEL_ID"], repo_type=os.environ.get("REPO_TYPE", "model"),
                         revision=os.environ.get("REVISION") or None, files_metadata=True)
total = sum(s.size or 0 for s in info.siblings
            if (not inc or any(fnmatch(s.rfilename, p) for p in inc))
            and not any(fnmatch(s.rfilename, p) for p in exc))
print(f"{total / 1024**3:.2f}")
PY
)
[ -n "$total_gb" ] && echo "Expected download size: ${total_gb} GB"

# Log progress in GB every PROGRESS_INTERVAL seconds (includes in-flight .incomplete files)
progress() {
  while true; do
    sleep "${PROGRESS_INTERVAL:-30}"
    kb=$(du -sk "${LOCAL_DIR:-/data}" 2>/dev/null | cut -f1)
    awk -v kb="${kb:-0}" -v t="$total_gb" -v color="${PROGRESS_COLOR:-true}" 'BEGIN {
      g = kb / 1024 / 1024
      if (t + 0 <= 0) { printf "Progress: %.2f GB downloaded\n", g; exit }
      pct = g / t * 100; if (pct > 100) pct = 100
      w = 30; filled = int(pct / 100 * w + 0.5)
      bar = ""; for (i = 0; i < w; i++) bar = bar (i < filled ? "█" : "░")
      on = off = ""
      if (color == "true") {
        off = "\033[0m"
        on = pct < 34 ? "\033[31m" : (pct < 67 ? "\033[33m" : "\033[32m")
      }
      printf "%s[%s]%s %5.1f%%  %.2f / %.2f GB\n", on, bar, off, pct, (g > t ? t : g), t
    }'
  done
}
progress &
progress_pid=$!

# shellcheck disable=SC2086
if hf download $args; then rc=0; else rc=$?; fi
kill "$progress_pid" 2>/dev/null || true
[ "$rc" -eq 0 ] || exit "$rc"
echo "Download complete"
du -sh "${LOCAL_DIR:-/data}" 2>/dev/null || true

# Upload to S3 when configured (S3_BUCKET_NAME set)
if [ -n "${S3_BUCKET_NAME:-}" ]; then
  : "${LOCAL_DIR:?LOCAL_DIR must be set to upload to S3}"
  : "${S3_ENDPOINT_URL:?S3_ENDPOINT_URL must be set}"
  dest_path="${S3_PATH:-}"
  dest_path="${dest_path#/}"; dest_path="${dest_path%/}"
  if [ "${S3_APPEND_MODEL_ID:-true}" = "true" ]; then
    dest_path="${dest_path:+$dest_path/}${MODEL_ID}"
  fi
  dest="s3://${S3_BUCKET_NAME}/${dest_path}"
  extra=""
  [ "${S3_DELETE:-false}" = "true" ] && extra="--delete"
  echo "Uploading $LOCAL_DIR to $dest"

  # Total upload size in GB (excludes .cache, matching the sync)
  up_total_gb=$(find "$LOCAL_DIR" -path "$LOCAL_DIR/.cache" -prune -o -type f -exec wc -c {} + 2>/dev/null \
    | awk '$2 != "total" { s += $1 } END { printf "%.2f", s / 1024^3 }' || true)
  [ -n "$up_total_gb" ] && echo "Expected upload size: ${up_total_gb} GB"

  # Log upload progress based on files the sync has finished ("upload:" lines)
  up_log=$(mktemp)
  upload_progress() {
    while true; do
      sleep "${PROGRESS_INTERVAL:-30}"
      bytes=$(sed -n 's/^upload: \(.*\) to s3:\/\/.*/\1/p' "$up_log" \
        | while IFS= read -r f; do wc -c < "$f" 2>/dev/null || echo 0; done \
        | awk '{ s += $1 } END { print s + 0 }')
      awk -v b="${bytes:-0}" -v t="$up_total_gb" -v color="${PROGRESS_COLOR:-true}" 'BEGIN {
        g = b / 1024^3
        if (t + 0 <= 0) { printf "Upload progress: %.2f GB uploaded\n", g; exit }
        pct = g / t * 100; if (pct > 100) pct = 100
        w = 30; filled = int(pct / 100 * w + 0.5)
        bar = ""; for (i = 0; i < w; i++) bar = bar (i < filled ? "█" : "░")
        on = off = ""
        if (color == "true") {
          off = "\033[0m"
          on = pct < 34 ? "\033[31m" : (pct < 67 ? "\033[33m" : "\033[32m")
        }
        printf "Upload %s[%s]%s %5.1f%%  %.2f / %.2f GB\n", on, bar, off, pct, (g > t ? t : g), t
      }'
    done
  }
  upload_progress &
  up_pid=$!

  # S3_CLI_ARGS is intentionally unquoted (may hold --no-verify-ssl)
  # shellcheck disable=SC2086
  aws ${S3_CLI_ARGS:-} --endpoint-url "$S3_ENDPOINT_URL" s3 sync "$LOCAL_DIR" "$dest" \
    --exclude ".cache/*" --no-progress $extra >"$up_log" 2>&1 &
  aws_pid=$!
  tail -f "$up_log" &
  tail_pid=$!
  if wait "$aws_pid"; then up_rc=0; else up_rc=$?; fi
  sleep 1
  kill "$up_pid" "$tail_pid" 2>/dev/null || true
  rm -f "$up_log"
  [ "$up_rc" -eq 0 ] || { echo "Upload failed (exit $up_rc)"; exit "$up_rc"; }
  echo "Upload complete"
fi
