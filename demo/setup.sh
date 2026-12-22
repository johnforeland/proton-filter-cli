# Source this from a demo tape: . demo/setup.sh [logged-out]
#
# With "logged-out" the shell starts without a session, for the login demo.
#
# Builds the demo binary (it can reach only the mock server on 127.0.0.1) and
# the mock server, starts the server, and leaves the shell with a throwaway home
# folder, a fake session, and sample filters. Nothing real is read or changed:
# no keyring, no real profile, no Proton.
set -e
DEMO_SRC="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DEMO_DIR="$(mktemp -d /tmp/pf.XXXX)"
mkdir -p "$DEMO_DIR/bin" "$DEMO_DIR/home"

# Start the mock on a free port, then build the demo binary for that port.
(cd "$DEMO_SRC" && go build -o "$DEMO_DIR/bin/demo-server" ./demo/server)
"$DEMO_DIR/bin/demo-server" -port 0 >"$DEMO_DIR/server.log" 2>&1 &
DEMO_SERVER=$!
disown
trap 'kill $DEMO_SERVER 2>/dev/null; rm -rf "$DEMO_DIR"' EXIT
DEMO_PORT=
for _ in $(seq 100); do
	DEMO_PORT="$(sed -n 's/.*listening on 127\.0\.0\.1:\([0-9]*\)$/\1/p' "$DEMO_DIR/server.log")"
	[ -n "$DEMO_PORT" ] && break
	sleep 0.1
done
[ -n "$DEMO_PORT" ] || { echo "demo server did not start" >&2; return 1; }
(cd "$DEMO_SRC" && go build -tags demo \
	-ldflags "-X github.com/johnforeland/proton-filter-cli/v2/internal/cli.demoAPI=http://127.0.0.1:$DEMO_PORT" \
	-o "$DEMO_DIR/bin/proton-filter" ./cmd/proton-filter)

export HOME="$DEMO_DIR/home"
unset XDG_CONFIG_HOME PROTON_ACCESS_TOKEN PROTON_UID PROTON_USERNAME PROTON_PASSWORD
case "$(uname)" in
Darwin) APP="$HOME/Library/Application Support/proton-filter" ;;
*) APP="$HOME/.config/proton-filter" ;;
esac
ROOT="$HOME/proton-filter"
mkdir -p "$APP" "$ROOT/filters"
printf '{"root": "%s", "layout": "single"}\n' "$ROOT" >"$APP/config.json"
cp "$DEMO_SRC"/examples/*.sieve "$ROOT/filters/"

export PROTON_CREDENTIALS_FILE="$DEMO_DIR/session.json"
if [ "${1:-}" != "logged-out" ]; then
	printf '{"profiles": {"default": {"uid": "demo-uid", "refresh_token": "demo-refresh-0"}}}\n' >"$PROTON_CREDENTIALS_FILE"
	chmod 600 "$PROTON_CREDENTIALS_FILE"
fi

export PATH="$DEMO_DIR/bin:$PATH"
cd "$HOME"
export PS1='$ '

set +e
