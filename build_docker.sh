#!/usr/bin/env bash
set -euo pipefail

IMAGE_NAME=${1:-hwj-go-0216:local}
PLATFORM=${2:-linux/amd64}
BUILDER=${BUILDER:-default}

case "$PLATFORM" in
  linux/amd64|linux/arm64) ;;
  *) echo "unsupported platform: $PLATFORM" >&2; exit 2 ;;
esac

docker buildx build \
  --builder "$BUILDER" \
  --platform "$PLATFORM" \
  --network none \
  --load \
  --tag "$IMAGE_NAME" \
  .
