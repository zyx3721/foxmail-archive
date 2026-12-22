#!/usr/bin/env bash
# Build macOS packages (amd64 + arm64). Works on macOS and Linux (cross-compile, CGO disabled).
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

VERSION="${VERSION:-1.0.0-dev}"
GO_BIN="${GO_BIN:-go}"

if [[ "$GO_BIN" == */* ]] && [ -x "$GO_BIN" ]; then
  GO_ROOT_CAND="$(cd "$(dirname "$GO_BIN")/.." 2>/dev/null && (pwd -W 2>/dev/null || pwd))"
  if [ -f "$GO_ROOT_CAND/VERSION" ] && grep -q '^go1\.20' "$GO_ROOT_CAND/VERSION" 2>/dev/null; then
    export GOROOT="$GO_ROOT_CAND"
  fi
fi

if ! "$GO_BIN" version 2>/dev/null | grep -q 'go1\.20\.'; then
  echo "错误：macOS 构建同样锁定 Go 1.20.x 以保持与项目工具链一致（当前：$("$GO_BIN" version 2>&1)）。" >&2
  echo "提示：设置 GO_BIN 指向 go1.20.14 的 go 可执行文件。" >&2
  exit 1
fi

VERSION="${VERSION#v}"
BUILD_VERSION="${BUILD_VERSION:-v${VERSION}}"
BUILD_COMMIT="${BUILD_COMMIT:-$(git rev-parse --short HEAD 2>/dev/null || echo unknown)}"
BUILD_DATE="${BUILD_DATE:-$(TZ=CST-8 date +"%Y-%m-%dT%H:%M:%S%:z")}"
LDFLAGS="-s -w -X foxmail-archive/internal/buildinfo.Version=${BUILD_VERSION} -X foxmail-archive/internal/buildinfo.Commit=${BUILD_COMMIT} -X foxmail-archive/internal/buildinfo.BuildDate=${BUILD_DATE}"
echo "==> 构建信息：${BUILD_VERSION} (${BUILD_COMMIT}, ${BUILD_DATE})"

echo "==> 构建前端（Vite 5 + React 18 + Tailwind 3）"
if [ -f web/package-lock.json ]; then
  (cd web && npm ci --no-audit --no-fund && npm run build)
else
  (cd web && npm install --no-audit --no-fund && npm run build)
fi

mkdir -p dist

for ARCH in amd64 arm64; do
  echo "==> 编译 macOS ${ARCH}"
  CGO_ENABLED=0 GOOS=darwin GOARCH="$ARCH" "$GO_BIN" build -trimpath \
    -ldflags "${LDFLAGS}" \
    -o "dist/foxmail-archive-darwin-${ARCH}" ./cmd/foxmail-archive
  PKG_NAME="foxmail-archive_${VERSION}_darwin_${ARCH}"
  PKG_DIR="dist/${PKG_NAME}"
  rm -rf "$PKG_DIR"
  mkdir -p "$PKG_DIR"
  cp "dist/foxmail-archive-darwin-${ARCH}" "$PKG_DIR/foxmail-archive"
  chmod +x "$PKG_DIR/foxmail-archive"
  cp packaging/macos/启动.command "$PKG_DIR/启动.command"
  chmod +x "$PKG_DIR/启动.command"
  cp packaging/macos/foxmail-backup-macos.sh "$PKG_DIR/foxmail-backup-macos.sh"
  chmod +x "$PKG_DIR/foxmail-backup-macos.sh"
  cp packaging/macos/使用说明.txt "$PKG_DIR/使用说明.txt"

  rm -f "dist/${PKG_NAME}.tar.gz"
  tar -C dist -czf "dist/${PKG_NAME}.tar.gz" "${PKG_NAME}"
  echo "已生成：dist/${PKG_NAME}.tar.gz"
done
