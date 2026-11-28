#!/usr/bin/env bash
set -euo pipefail

root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
destination="${1:-$root/dist}"
version="${2:-}"
if [[ -z "$version" ]]; then
  version="$(git -C "$root" describe --exact-match --tags --match 'v[0-9]*' HEAD 2>/dev/null || printf 'v0.0.0-dev')"
fi
if [[ ! "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[A-Za-z0-9][A-Za-z0-9.-]*)?$ ]]; then
  printf 'Expected a release version such as v0.1.0, got %s\n' "$version" >&2
  exit 1
fi
mkdir -p "$destination"
destination="$(cd -- "$destination" && pwd)"
cd -- "$root"

release_name() {
  printf 'codex-discord-bridge-%s-amd64-%s' "$1" "$version"
}

staging="$(mktemp -d "$destination/.package.XXXXXX")"
cleanup() {
  local platform name
  for platform in darwin windows linux; do
    name="$(release_name "$platform")"
    rm -f "$staging/$platform/SKILL.md" "$staging/$platform/config.example.json" \
      "$staging/$platform/install.sh" "$staging/$platform/install.ps1" \
      "$staging/$platform/bin/$name" "$staging/$platform/bin/$name.exe" \
      "$staging/$name" "$staging/$name.exe" "$staging/$name.tar.gz" "$staging/$name.zip"
    if [[ -d "$staging/$platform/bin" ]]; then rmdir "$staging/$platform/bin"; fi
    if [[ -d "$staging/$platform" ]]; then rmdir "$staging/$platform"; fi
  done
  rm -f "$staging/SHA256SUMS"
  rmdir "$staging"
}
trap cleanup EXIT

artifacts=()
for platform in darwin windows linux; do
  package="$staging/$platform"
  name="$(release_name "$platform")"
  binary="$name"
  archive="$name.tar.gz"
  installer=install.sh
  if [[ "$platform" == windows ]]; then
    binary+=.exe
    archive="$name.zip"
    installer=install.ps1
  fi
  mkdir -p "$package/bin"
  GOOS="$platform" GOARCH=amd64 CGO_ENABLED=0 go build -trimpath \
    -ldflags "-X github.com/yangwu91/codex-discord-bridge-skill/internal/bridge.Version=$version" \
    -o "$package/bin/$binary" ./cmd/codex-discord-bridge
  cp .agents/skills/codex-discord/SKILL.md .agents/skills/codex-discord/config.example.json "scripts/$installer" "$package/"
  cp "$package/bin/$binary" "$staging/$binary"
  if [[ "$platform" == windows ]]; then
    (cd -- "$package" && zip -q "$staging/$archive" SKILL.md config.example.json "$installer" "bin/$binary")
  else
    COPYFILE_DISABLE=1 tar -C "$package" -czf "$staging/$archive" SKILL.md config.example.json "$installer" "bin/$binary"
  fi
  artifacts+=("$binary" "$archive")
done

cd -- "$staging"
if command -v sha256sum >/dev/null; then
  sha256sum "${artifacts[@]}" > SHA256SUMS
else
  shasum -a 256 "${artifacts[@]}" > SHA256SUMS
fi
mv -f "${artifacts[@]}" SHA256SUMS "$destination/"
cd -- "$destination"
