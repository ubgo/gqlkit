#!/bin/sh
# Re-make docs/commands/screenshots from real runs of the acme example
# against mockapi (both built into a temporary folder, mockapi on a free
# port, everything removed at exit). Needs Go, Python 3 with Pillow.
#   task docs:commands-screenshots
set -eu
root="$(cd "$(dirname "$0")/.." && pwd)"
work="$(mktemp -d "${TMPDIR:-/tmp}/acme-shots.XXXXXX")"
pid=""
cleanup() { [ -n "$pid" ] && kill "$pid" 2>/dev/null || true; rm -rf -- "$work"; }
trap cleanup EXIT
(cd "$root/examples/commands/acme" && GOWORK=off go build -o "$work/acme" .)
(cd "$root/mockapi" && GOWORK=off go build -o "$work/mockapi" .)
# A port the system says is free: a fixed one may be another server's.
port="$(python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])')"
PORT=$port "$work/mockapi" >/dev/null 2>&1 &
pid=$!
sleep 1
kill -0 "$pid" || { echo "mockapi did not start on port $port" >&2; exit 1; }
export ACME_HOST="http://127.0.0.1:$port" ACME_TOKEN=tok_demo
acme() { "$work/acme" "$@"; }
# Each transcript: the command line, then its output (stdout and stderr).
shot() { title="$1"; out="$2"; shift 2; : > "$work/t.txt"
  for c in "$@"; do printf '$ acme %s\n' "$c" >> "$work/t.txt"; eval "acme $c" >> "$work/t.txt" 2>&1 || true; printf '\n' >> "$work/t.txt"; done
  python3 "$root/scripts/terminal-shot.py" "$title" "$work/t.txt" "$root/docs/commands/screenshots/$out"; }
shot "acme --help" help.png "--help"
shot "acme: tables on a terminal" table-output.png "todo list -o table" "todo stats --by-user -o yaml" "todo list --jq '.[] | {id, user: .user.name}'"
shot "acme: what an agent sees" agent-errors-and-dry-run.png "todo delete 1" "sum 2 3 --dry-run" "fail --code todo.NOT_FOUND --message 'no such todo'" "todo get 999"
