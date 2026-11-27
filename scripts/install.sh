#!/usr/bin/env bash
set -euo pipefail

source_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
destination="${1:-$HOME/.agents/skills/codex-discord}"
if [[ "$destination" != /* ]]; then
  destination="$PWD/$destination"
fi
binary=bin/codex-discord-bridge
source_binary="$source_dir/$binary"

if [[ ! -f "$source_binary" ]]; then
  case "$(uname -s)" in
    Darwin) platform=darwin ;;
    Linux) platform=linux ;;
    *) printf '%s\n' 'This installer supports macOS and Linux.' >&2; exit 1 ;;
  esac
  candidates=("$source_dir"/bin/codex-discord-bridge-"$platform"-amd64-v*)
  if [[ ${#candidates[@]} -eq 1 && -f "${candidates[0]}" ]]; then
    source_binary="${candidates[0]}"
  fi
fi

if [[ ! -f "$source_binary" || ! -f "$source_dir/SKILL.md" || ! -f "$source_dir/config.example.json" ]]; then
  printf '%s\n' 'Run install.sh from the extracted macOS or Linux release package.' >&2
  exit 1
fi

umask 077
mkdir -p -- "$destination" "$destination/bin"
for name in private state; do
  if [[ -L "$destination/$name" ]]; then
    printf 'Expected a local directory at %s\n' "$destination/$name" >&2
    exit 1
  fi
  mkdir -p -- "$destination/$name"
  chmod 700 "$destination/$name"
done

temporary=
trap 'if [[ -n "$temporary" ]]; then rm -f -- "$temporary"; fi' EXIT
copy_release_file() {
  local source="$1" name="$2" mode="$3"
  temporary="$(mktemp "$destination/$name.XXXXXX")"
  install -m "$mode" "$source" "$temporary"
  mv -f -- "$temporary" "$destination/$name"
  temporary=
}

copy_release_file "$source_binary" "$binary" 755
copy_release_file "$source_dir/SKILL.md" SKILL.md 644
copy_release_file "$source_dir/config.example.json" config.example.json 644
if [[ ! -e "$destination/config.json" && ! -L "$destination/config.json" ]]; then
  (set -C; cat -- "$source_dir/config.example.json" > "$destination/config.json") || [[ -f "$destination/config.json" ]]
fi

printf 'Installed Codex Discord Bridge at %s\n' "$destination"
