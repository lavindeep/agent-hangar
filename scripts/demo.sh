#!/usr/bin/env bash
# Try Agent Hangar without touching your real setup.
#
# Builds three pretend machines in a temporary folder, each with its own home folder and
# its own files, all sharing one local git repository. Starts a dashboard for two of them.
# Nothing outside the temporary folder is read or written.
#
# Usage: scripts/demo.sh [first port, default 4801]
#    or: curl -fsSLo hangar-demo.sh https://raw.githubusercontent.com/lavindeep/agent-hangar/main/scripts/demo.sh && bash hangar-demo.sh
# The demo uses the first port and the one after it. HANGAR_DEMO_DIR picks the folder, which
# is hangar-demo in $TMPDIR, or in /tmp, unless you set it.
# Running again stops the demo in that folder and deletes it. If the folder isn't empty and
# this script didn't make it, the script deletes nothing and exits.
# Runs the hangar built in this repository, or else the one on your PATH, or else downloads
# the latest release into the temporary folder.
set -euo pipefail

PORT=${1:-4801}
WORLD=${HANGAR_DEMO_DIR:-${TMPDIR:-/tmp}/hangar-demo}
case $WORLD in /*) ;; *) WORLD=$PWD/$WORLD ;; esac

# The command that runs this demo again in the same folder, as it was started. It names the
# folder, so it never runs in another one, which would stop and delete the demo there.
rerun="HANGAR_DEMO_DIR=$(printf %q "$WORLD") "
script=${BASH_SOURCE[0]:-}
case $script in /* | "") ;; *) script=$PWD/$script ;; esac
# bash <(curl ...) runs the script from a pipe, which can't be run again.
if [ -f "$script" ]; then
	rerun="${rerun}bash $(printf %q "$script")"
else
	rerun="curl -fsSLo hangar-demo.sh https://raw.githubusercontent.com/lavindeep/agent-hangar/main/scripts/demo.sh && ${rerun}bash hangar-demo.sh"
fi

# A demo this script made has a d wrapper whose second line names this folder. Only such a
# folder, or an empty one, is deleted, and only its pids are stopped. A folder that can't be
# read counts as not empty.
made_here=false
if [ "$(sed -n '2{p;q;}' "$WORLD/d" 2>/dev/null)" = "world=$(printf %q "$WORLD")" ]; then
	made_here=true
fi
if [ -e "$WORLD" ] && ! $made_here && [ -n "$(ls -A "$WORLD" 2>/dev/null || echo unreadable)" ]; then
	echo "$WORLD isn't empty and isn't a demo this script made, so pick another folder with HANGAR_DEMO_DIR or empty this one." >&2
	exit 1
fi
if $made_here && [ -f "$WORLD/pids" ]; then
	xargs kill 2>/dev/null < "$WORLD/pids" || true
fi
rm -rf "$WORLD"
mkdir -p "$WORLD"
# Marks the folder as a demo at once, with the wrapper's first two lines, so a start that fails
# can run again. The full wrapper below replaces it.
printf '#!/usr/bin/env bash\nworld=%q\n' "$WORLD" > "$WORLD/d"

BIN=
# The hangar built in this repository, only when the script runs from a clone of it.
if [ -n "${BASH_SOURCE[0]:-}" ] && [ -f "$(dirname "${BASH_SOURCE[0]}")/../go.mod" ] && [ -x "$(dirname "${BASH_SOURCE[0]}")/../hangar" ]; then
	BIN=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)/hangar
elif command -v hangar > /dev/null; then
	BIN=$(command -v hangar)
else
	curl -fsSL https://raw.githubusercontent.com/lavindeep/agent-hangar/main/install.sh |
		HANGAR_INSTALL_DIR="$(CDPATH= cd -- "$WORLD" && pwd)/bin" sh > /dev/null
	BIN=$WORLD/bin/hangar
fi
git init --quiet --bare "$WORLD/remote.git"

# ./d <machine> <hangar arguments> runs the binary as that pretend machine.
# The paths go in quoted for bash, so a quote or a $ in them stays part of the path.
{
	echo '#!/usr/bin/env bash'
	printf 'world=%q\nbin=%q\n' "$WORLD" "$BIN"
	echo 'machine=$1; shift'
	echo 'HOME="$world/$machine/home" HANGAR_DIR="$world/$machine/hangar" exec "$bin" "$@"'
} > "$WORLD/d"
chmod +x "$WORLD/d"

put() {
	mkdir -p "$(dirname "$1")"
	printf '%s' "$2" > "$1"
}

# linuxbox: the machine with the most set up.
H=$WORLD/linuxbox/home
put "$H/.claude/CLAUDE.md" $'# How I work\n\n- Keep implementations simple.\n- Ask before adding a dependency.\n- Run the tests before you say a task is done.\n'
put "$H/.codex/AGENTS.md" $'# How I work\n\n- Keep implementations simple.\n- Ask before adding a dependency.\n- Run the tests before you say a task is done.\n'
put "$H/.claude/skills/review/SKILL.md" $'---\nname: review\ndescription: Review a diff for bugs before a pull request.\n---\n\n# Review\n\nRead the diff. Report bugs first, then style.\n'
put "$H/.claude/skills/review/checklist.md" $'- Does every new branch have a test?\n- Does any error get swallowed?\n'
put "$H/.claude/skills/release-notes/SKILL.md" $'---\nname: release-notes\ndescription: Write release notes from merged pull requests.\n---\n\n# Release notes\n\nGroup changes by what the user sees.\n'
put "$H/.claude/agents/researcher.md" $'---\nname: researcher\ndescription: Reads code and reports findings. Never edits.\n---\n\nYou read code and report what you find.\n'

# macbook: its own version of the instructions and of one skill, plus a skill of its own.
# Claude Code and Antigravity read the same instructions there, so they never disagree.
H=$WORLD/macbook/home
instructions=$'# How I work\n\n- Keep implementations simple.\n- Ask before adding a dependency.\n- Prefer pnpm on this laptop.\n'
put "$H/.claude/CLAUDE.md" "$instructions"
put "$H/.claude/skills/review/SKILL.md" $'---\nname: review\ndescription: Review a diff for bugs before a pull request.\n---\n\n# Review\n\nRead the diff. Report bugs first, then style. Keep it under ten findings.\n'
put "$H/.claude/skills/review/checklist.md" $'- Does every new branch have a test?\n- Does any error get swallowed?\n'
put "$H/.claude/skills/ios-build/SKILL.md" $'---\nname: ios-build\ndescription: Build and run the iOS app in the simulator.\n---\n\n# iOS build\n\nUse xcodebuild with the Debug scheme.\n'
put "$H/.gemini/GEMINI.md" "$instructions"

# gaming-pc: nearly empty, and it runs no background program.
H=$WORLD/gaming-pc/home
put "$H/.claude/skills/unity/SKILL.md" $'---\nname: unity\ndescription: Work in a Unity project.\n---\n\n# Unity\n\nNever commit the Library folder.\n'

for machine in linuxbox macbook gaming-pc; do
	"$WORLD/d" "$machine" init "$WORLD/remote.git" --name "$machine" --no-service > /dev/null
done

: > "$WORLD/pids"
"$WORLD/d" linuxbox serve --port "$PORT" > "$WORLD/linuxbox.log" 2>&1 &
echo $! >> "$WORLD/pids"
"$WORLD/d" macbook serve --port "$((PORT + 1))" > "$WORLD/macbook.log" 2>&1 &
echo $! >> "$WORLD/pids"
sleep 2
for log in linuxbox macbook; do
	if ! grep -q "is running" "$WORLD/$log.log"; then
		echo "The $log dashboard didn't start:" >&2
		cat "$WORLD/$log.log" >&2
		echo "Pass a free first port. The demo also uses the one after it. For example: $rerun $((PORT + 2))" >&2
		xargs kill 2>/dev/null < "$WORLD/pids" || true
		rm -f "$WORLD/pids"
		exit 1
	fi
done
"$WORLD/d" gaming-pc sync > /dev/null

# Each path is shown quoted for the shell, so a copied command acts on this folder alone.
W=$(printf %q "$WORLD")
cat <<EOF
Three pretend machines are ready in $W

  linuxbox dashboard   http://127.0.0.1:$PORT
  macbook dashboard    http://127.0.0.1:$((PORT + 1))
  gaming-pc            no dashboard. Sync it by hand: $W/d gaming-pc sync

Run the command line as a machine:   $W/d macbook status
Edit a file as a machine:            $W/linuxbox/home/.claude/CLAUDE.md
Stop the dashboards:                 xargs kill < $W/pids
Start over:                          $rerun $PORT
Clean up:                            xargs kill < $W/pids; rm -rf $W
EOF
