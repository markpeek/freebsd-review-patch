#!/bin/sh
#
# Install the freebsd-review helper and the freebsd-review-patch skill.
# The Makefile's install targets call this script.
#
# Usage: install-helper.sh bin | skills | uninstall | check
#
# Environment:
#   DESTDIR        staging root prepended to every installed path
#   BINDIR         directory for the helper binary (required for bin)
#   CODEX_SKILLS   Codex skill directory; empty to skip Codex
#   CLAUDE_SKILLS  Claude Code skill directory; empty to skip Claude Code

set -eu

skill=freebsd-review-patch
cd "$(dirname "$0")/.."
self=$(pwd)/scripts/install-helper.sh

: "${DESTDIR:=}" "${BINDIR:=}" "${CODEX_SKILLS:=}" "${CLAUDE_SKILLS:=}"

die() {
	echo "install-helper.sh: $*" >&2
	exit 1
}

# Warn when the installed binary is not what PATH would run. A staged
# install says nothing about PATH, so it is not checked.
warn_path() {
	[ -z "$DESTDIR" ] || return 0
	dir=${BINDIR%/}
	case ":$PATH:" in
	*":$dir:"* | *":$dir/:"*)
		found=$(command -v freebsd-review || true)
		if [ "$found" != "$dir/freebsd-review" ]; then
			echo "warning: $found comes before $dir/freebsd-review in PATH" >&2
		fi
		;;
	*)
		echo "warning: $dir is not in PATH; add it so agents can run freebsd-review" >&2
		;;
	esac
}

install_bin() {
	[ -n "$BINDIR" ] || die "BINDIR is not set"
	[ -x bin/freebsd-review ] || die "bin/freebsd-review is missing; run make build"
	mkdir -p "$DESTDIR$BINDIR"
	install -m 755 bin/freebsd-review "$DESTDIR$BINDIR/freebsd-review"
	echo "installed $DESTDIR$BINDIR/freebsd-review"
	warn_path
}

# Replace an installed skill rather than copying over it, so files removed
# from the repository do not remain. The new copy is assembled beside the old
# one and swapped in. A helper binary kept in the old copy's scripts/ stays.
# A symlinked skill, such as one pointing at a checkout, is left alone.
install_skill() {
	parent=$DESTDIR$1
	dest=$parent/$skill
	if [ -L "$dest" ]; then
		echo "skipped $dest: it is a symlink to $(readlink "$dest")" >&2
		return 0
	fi
	mkdir -p "$parent"
	tmp=$(mktemp -d "$parent/.$skill.XXXXXX")
	trap 'rm -rf "$tmp"' EXIT
	cp -R "skills/$skill/." "$tmp/"
	rm -f "$tmp/embed.go"
	chmod 755 "$tmp"
	if [ -e "$dest/scripts/freebsd-review" ]; then
		mkdir -p "$tmp/scripts"
		cp -p "$dest/scripts/freebsd-review" "$tmp/scripts/"
	fi
	if [ -e "$dest" ]; then
		mv "$dest" "$tmp.old"
		if ! mv "$tmp" "$dest"; then
			mv "$tmp.old" "$dest"
			die "could not replace $dest"
		fi
		rm -rf "$tmp.old"
	else
		mv "$tmp" "$dest"
	fi
	trap - EXIT
	echo "installed $dest"
}

install_skills() {
	for dir in "$CODEX_SKILLS" "$CLAUDE_SKILLS"; do
		[ -z "$dir" ] || install_skill "$dir"
	done
}

uninstall() {
	if [ -n "$BINDIR" ]; then
		rm -f "$DESTDIR$BINDIR/freebsd-review"
		echo "removed $DESTDIR$BINDIR/freebsd-review"
	fi
	for dir in "$CODEX_SKILLS" "$CLAUDE_SKILLS"; do
		[ -n "$dir" ] || continue
		rm -rf "$DESTDIR$dir/$skill"
		echo "removed $DESTDIR$dir/$skill"
	done
}

# Install into a temporary root and check the result.
check() {
	root=$(mktemp -d)
	trap 'rm -rf "$root"' EXIT
	DESTDIR=$root BINDIR=/usr/bin CODEX_SKILLS=/codex CLAUDE_SKILLS=/claude \
	    sh "$self" bin >/dev/null
	DESTDIR=$root BINDIR=/usr/bin CODEX_SKILLS=/codex CLAUDE_SKILLS=/claude \
	    sh "$self" skills >/dev/null
	test -x "$root/usr/bin/freebsd-review" || die "check: binary not installed"
	test -f "$root/codex/$skill/SKILL.md" || die "check: Codex skill not installed"
	test -f "$root/claude/$skill/references/checks/syscalls.md" ||
	    die "check: Claude Code skill incomplete"
	test ! -e "$root/codex/$skill/embed.go" || die "check: embed.go installed"
	mkdir -p "$root/linked/target" "$root/claude-link"
	ln -s "$root/linked/target" "$root/claude-link/$skill"
	DESTDIR=$root CODEX_SKILLS= CLAUDE_SKILLS=/claude-link \
	    sh "$self" skills >/dev/null 2>&1
	test -L "$root/claude-link/$skill" && test -z "$(ls -A "$root/linked/target")" ||
	    die "check: symlinked skill was replaced"
	echo "install check passed"
}

case "${1:-}" in
bin) install_bin ;;
skills) install_skills ;;
uninstall) uninstall ;;
check) check ;;
*) die "usage: install-helper.sh bin | skills | uninstall | check" ;;
esac
