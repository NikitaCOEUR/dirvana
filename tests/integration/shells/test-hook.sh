#!/bin/sh
# Drives the hook that `dirvana setup` installed through a real interactive
# session: the shell starts with the user's own configuration, and the cd it
# is given must load the project's aliases through the hook alone
# (PROMPT_COMMAND, chpwd or --on-variable PWD), then unload them on leaving.
#
# The hook does nothing unless stdin is a terminal, as it is in a user's
# session, so script(1) gives the shell a pseudo-terminal and types the input
# lines into it. The shell writes what it observed to files: the terminal
# echoes every input line, so its output would contain the expected text
# whether the commands worked or not.
#
# Usage: test-hook.sh <bash|zsh|fish> <output expected from testcmd>
set -eu

shell=$1
expected=$2

out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT

case $shell in
fish) rc=$HOME/.config/fish/config.fish ;;
*) rc=$HOME/.${shell}rc ;;
esac

cat >"$out/input" <<EOF
cd /test/project
testcmd >$out/inside 2>&1
cd /test/project/hook-sub
testcmd >$out/sub 2>&1
alias testcmd='echo from the rc file'
. $rc
testcmd >$out/sourced 2>&1
cd /
type testcmd >$out/type 2>&1 || echo gone >$out/gone
exit
EOF

case $shell in
# fish asks the terminal about its features and waits 10 s for an answer
# script(1) never gives
fish) session="env fish_features=no-query-term fish -i" ;;
*) session="$shell -i" ;;
esac

mkdir -p /test/project/hook-sub

# Started outside the project, so only the cd can load its aliases
cd /
status=0
timeout 60 script -qec "$session" /dev/null <"$out/input" >"$out/session" 2>&1 || status=$?

fail() {
    echo "✗ $1"
    echo "--- interactive session (exit $status) ---"
    cat -v "$out/session"
    exit 1
}

[ "$status" -eq 0 ] || fail "interactive $shell did not exit cleanly"
grep -qF "$expected" "$out/inside" 2>/dev/null ||
    fail "alias not run after cd into the project (got: $(cat "$out/inside" 2>/dev/null))"
echo "✓ cd into the project loaded the alias through the installed hook"
grep -qF "$expected" "$out/sub" 2>/dev/null ||
    fail "alias lost in a subdirectory of the project (got: $(cat "$out/sub" 2>/dev/null))"
echo "✓ cd within the project kept it"
grep -qF "$expected" "$out/sourced" 2>/dev/null ||
    fail "alias not restored by sourcing $rc again (got: $(cat "$out/sourced" 2>/dev/null))"
echo "✓ sourcing the rc file again loaded it back"
[ -f "$out/gone" ] ||
    fail "alias still defined after leaving the project (got: $(cat "$out/type"))"
echo "✓ cd out of the project unloaded it"
