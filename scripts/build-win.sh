#!/usr/bin/env bash
# Build the Windows x64 (Win7-compatible) package. Works on Windows Git Bash, macOS and Linux.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

VERSION="${VERSION:-1.0.0-dev}"
GO_BIN="${GO_BIN:-go}"

# If GO_BIN points at a local Go 1.20.14 toolchain, align GOROOT with it so an inherited
# GOROOT (e.g. from a newer Go installation) cannot cause "compile: version mismatch".
if [[ "$GO_BIN" == */* ]] && [ -x "$GO_BIN" ]; then
  GO_ROOT_CAND="$(cd "$(dirname "$GO_BIN")/.." 2>/dev/null && (pwd -W 2>/dev/null || pwd))"
  if [ -f "$GO_ROOT_CAND/VERSION" ] && grep -q '^go1\.20' "$GO_ROOT_CAND/VERSION" 2>/dev/null; then
    export GOROOT="$GO_ROOT_CAND"
  fi
fi

if ! "$GO_BIN" version 2>/dev/null | grep -q 'go1\.20\.'; then
  echo "错误：Win7 兼容构建必须使用 Go 1.20.x（当前：$("$GO_BIN" version 2>&1)）。" >&2
  echo "提示：设置 GO_BIN 指向 go1.20.14 的 go 可执行文件，例如 GO_BIN=/d/Golang/go-1.20.14/bin/go.exe" >&2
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

echo "==> 编译 Windows x64（CGO_ENABLED=0，Go 1.20.14）"
mkdir -p dist
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 "$GO_BIN" build -trimpath \
  -ldflags "${LDFLAGS}" \
  -o dist/foxmail-archive.exe ./cmd/foxmail-archive

PKG_NAME="foxmail-archive_${VERSION}_windows_amd64"
PKG_DIR="dist/${PKG_NAME}"
rm -rf "$PKG_DIR"
mkdir -p "$PKG_DIR"
cp dist/foxmail-archive.exe "$PKG_DIR/"
cp packaging/windows/使用说明.txt "$PKG_DIR/"

echo "==> 打包 zip"
rm -f "dist/${PKG_NAME}.zip"
PYTHON_BIN=""
for cand in python3 python; do
  if command -v "$cand" >/dev/null 2>&1 && "$cand" -c "import sys; sys.exit(0)" >/dev/null 2>&1; then
    PYTHON_BIN="$cand"
    break
  fi
done
if [ -n "$PYTHON_BIN" ]; then
  PKG_DIR="$PKG_DIR" OUT_ZIP="dist/${PKG_NAME}.zip" "$PYTHON_BIN" - <<'PY'
import os, zipfile
pkg_dir = os.environ["PKG_DIR"]
out_zip = os.environ["OUT_ZIP"]
with zipfile.ZipFile(out_zip, "w", zipfile.ZIP_DEFLATED) as zf:
    for root, _dirs, files in os.walk(pkg_dir):
        for name in sorted(files):
            full = os.path.join(root, name)
            zf.write(full, os.path.relpath(full, "dist"))
PY
elif command -v powershell.exe >/dev/null 2>&1; then
  powershell.exe -NoProfile -Command "Compress-Archive -Path 'dist/${PKG_NAME}' -DestinationPath 'dist/${PKG_NAME}.zip' -Force"
elif command -v zip >/dev/null 2>&1; then
  (cd dist && zip -qr "${PKG_NAME}.zip" "${PKG_NAME}")
else
  echo "错误：找不到可用的 Python、powershell.exe 或 zip，无法打包" >&2
  exit 1
fi
echo "已生成：dist/${PKG_NAME}.zip"
