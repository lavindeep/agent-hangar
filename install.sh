#!/bin/sh
# Install or update hangar on Linux or macOS:
#
#   curl -fsSLo hangar-install.sh https://raw.githubusercontent.com/lavindeep/agent-hangar/main/install.sh && sh hangar-install.sh && rm hangar-install.sh
#
# Downloads the latest release for this system, checks it against the release's checksums,
# and puts it in ~/.local/bin. When Agent Hangar already runs in the background from there,
# it restarts on the new version. HANGAR_INSTALL_DIR picks another folder.
set -eu

dir=${HANGAR_INSTALL_DIR:-$HOME/.local/bin}
base=${HANGAR_DOWNLOAD:-https://github.com/lavindeep/agent-hangar/releases/latest/download}
case $dir in
*:*)
	echo "PATH can't hold a folder whose name has a colon. Set HANGAR_INSTALL_DIR to another folder." >&2
	exit 1
	;;
/*) ;;
*)
	echo "HANGAR_INSTALL_DIR needs a full path, such as $HOME/bin." >&2
	exit 1
	;;
esac
if [ -d "$dir/hangar" ]; then
	echo "$dir/hangar is a folder, so nothing was installed. Move it, then run this again." >&2
	exit 1
fi

case $(uname -s) in
Linux) os=linux ;;
Darwin) os=macos ;;
*)
	echo "This script installs on Linux and macOS. On Windows, download hangar-windows-amd64.exe from https://github.com/lavindeep/agent-hangar/releases" >&2
	exit 1
	;;
esac
case $(uname -m) in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*)
	echo "There is no hangar release for $(uname -m)." >&2
	exit 1
	;;
esac
file=hangar-$os-$arch

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
curl -fsSL -o "$tmp/$file" "$base/$file"
curl -fsSL -o "$tmp/checksums.txt" "$base/checksums.txt"
(
	cd "$tmp"
	grep " $file\$" checksums.txt > expected
	if command -v sha256sum > /dev/null; then sha256sum -c --quiet expected; else shasum -a 256 -c --quiet expected; fi
) || {
	echo "The download doesn't match the release's checksum, so nothing was installed." >&2
	exit 1
}

# The new binary replaces the old one only after it runs here. The rename keeps the swap
# atomic, so a failed update leaves the working copy in place.
mkdir -p "$dir"
new=$(mktemp "$dir/.hangar.XXXXXX")
trap 'rm -rf "$tmp" "$new"' EXIT
install -m 755 "$tmp/$file" "$new"
if ! version=$("$new" version) || [ -z "$version" ]; then
	echo "The downloaded hangar doesn't run on this system, so nothing was installed." >&2
	exit 1
fi
mv -f "$new" "$dir/hangar"
echo "Installed $version in $dir"

# When hangar isn't on PATH, print the line that adds it for the shell the owner logs in
# with. The script never edits their shell files.
case $dir in
"$HOME"/*) shown=\$HOME${dir#"$HOME"} ;;
*) shown=$dir ;;
esac
shell=${SHELL:-}
shell=${shell##*/}
case ${shown#\$HOME} in
*[\'\"\$\`\\!]*) shell= ;;
esac
# A new terminal on macOS starts a login shell, and bash reads only the first of these it finds.
rc='~/.bashrc'
if [ "$os" = macos ]; then
	rc='~/.bash_profile'
	for file in .bash_profile .bash_login .profile; do
		if [ -f "$HOME/$file" ]; then rc="~/$file" && break; fi
	done
fi
case $shell in
zsh) add="echo 'export PATH=\"$shown:\$PATH\"' >> \"\${ZDOTDIR:-\$HOME}/.zshrc\"" ;;
bash) add="echo 'export PATH=\"$shown:\$PATH\"' >> $rc" ;;
fish) add="fish_add_path \"$shown\"" ;;
*) add= ;;
esac

# Agent Hangar keeps its folder where the binary's os.UserConfigDir puts it.
if [ -n "${HANGAR_DIR:-}" ]; then
	state=$HANGAR_DIR
elif [ "$os" = macos ]; then
	state="$HOME/Library/Application Support/agent-hangar"
else
	state="${XDG_CONFIG_HOME:-$HOME/.config}/agent-hangar"
fi

found=$(command -v hangar || true)
run=hangar
if [ -z "$found" ] || ! [ "$found" -ef "$dir/hangar" ]; then
	case ${shown#\$HOME} in
	*[\'\"\$\`\\!]*) run="'$(printf '%s' "$dir/hangar" | sed "s/'/'\\\\''/g")'" ;;
	*) run="\"$shown/hangar\"" ;;
	esac
fi

# The background program keeps running the old version until it restarts. Its service file
# holds the folder's real path, without links or a trailing slash.
real=$(cd "$dir" && pwd -P)
for service in "$HOME/.config/systemd/user/hangar.service" "$HOME/Library/LaunchAgents/dev.hangar.serve.plist"; do
	if [ -f "$service" ] && grep -qF "$real/hangar" "$service"; then
		if "$dir/hangar" service install > /dev/null; then
			echo "Restarted Agent Hangar on the new version."
		else
			echo "Restart Agent Hangar on the new version with: $run service install"
		fi
	fi
done

if [ -z "$found" ] && [ -n "$add" ]; then
	echo "$dir isn't on your PATH. Add it for $shell with this command, then open a new terminal:"
	echo "  $add"
elif [ -z "$found" ]; then
	echo "Add $dir to your PATH, then open a new terminal."
elif ! [ "$found" -ef "$dir/hangar" ]; then
	echo "Typing hangar runs $found, not this one. Remove that copy, or put $dir first on your PATH."
fi

# A machine that is already set up needs no init step.
if ! [ -f "$state/machine.json" ]; then
	if [ "$run" != hangar ]; then
		echo "Until then, run it by its full path."
	fi
	printf 'With the GitHub CLI signed in, run %s init to join or create agent-hangar-library on that account.\n' "$run"
	printf 'Otherwise, run %s init <address> with your private library or an empty private repository.\n' "$run"
	echo "Use the same library on every machine."
fi
