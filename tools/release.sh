#!/usr/bin/env bash
# Cross-platform build and package script for Micros Scan.
# Adapted from t8y2/motty's tools/release.sh workflow pattern.
#
# Usage:
#   bash tools/release.sh [--platforms mac,linux,windows] [--out DIR]
set -euo pipefail

here=$(cd "$(dirname "$0")/.." && pwd)
cd "$here"

platforms=""
out=""

while [ $# -gt 0 ]; do
	case "$1" in
	--platforms) platforms=$2; shift 2 ;;
	--out) out=$2; shift 2 ;;
	-h|--help)
		echo "Usage: bash tools/release.sh [--platforms mac,linux,windows] [--out DIR]"
		exit 0
		;;
	*)
		echo "unknown argument: $1" >&2
		exit 2
		;;
	esac
done

host_os=$(uname -s)
if [ -z "$platforms" ]; then
	if [ "$host_os" = "Darwin" ]; then
		platforms="mac,linux,windows"
	else
		platforms="linux,windows"
	fi
fi

want() {
	case ",$platforms," in
	*",$1,"*) return 0 ;;
	*) return 1 ;;
	esac
}

for p in ${platforms//,/ }; do
	case "$p" in
	mac|linux|windows) ;;
	*) echo "unknown platform: $p (expected: mac, linux, windows)" >&2; exit 2 ;;
	esac
done

if want mac && [ "$host_os" != "Darwin" ]; then
	echo "error: macOS packages require macOS + Xcode tools (current host: $host_os)." >&2
	echo "hint: run with --platforms linux,windows on this machine." >&2
	exit 1
fi

version=$(sed -n 's/^version *= *"\([^"]*\)".*/\1/p' viva.toml | head -1)
if [ -z "$version" ]; then
	echo "error: unable to read version from viva.toml" >&2
	exit 1
fi

out=${out:-"$here/build/release-$version"}
mkdir -p "$out"
out=$(cd "$out" && pwd)

work=$(mktemp -d)
cleanup() { rm -rf "$work"; }
trap cleanup EXIT

echo "== Building Micros Scan v$version (platforms: $platforms)"
go build -o "$work/viva-cli" github.com/vivaui/viva/cmd/viva

build_and_package() {
	local target=$1
	local arch=$2
	shift 2

	local program="$work/program-$target-$arch/micros-scan"
	if [ "$target" = "windows" ]; then
		program="${program}.exe"
	fi

	echo "--> [$target/$arch] viva build"
	"$work/viva-cli" build --target "$target" --arch "$arch" -o "$program"

	echo "--> [$target/$arch] viva package ($*)"
	"$work/viva-cli" package --target "$target" --arch "$arch" --program "$program" "$@"
}

if want mac; then
	echo "== macOS"
	for arch in arm64 amd64; do
		mkdir -p "$work/mac-$arch"
		build_and_package darwin "$arch" -o "$work/mac-$arch/Micros Scan.app" --format zip,dmg
		cp "$work/mac-$arch/"*.zip "$work/mac-$arch/"*.dmg "$out/"
	done
fi

if want linux; then
	echo "== Linux"
	for arch in amd64 arm64; do
		build_and_package linux "$arch" --format tar.gz,deb,rpm -o "$out"
	done
fi

if want windows; then
	echo "== Windows"
	for arch in amd64 arm64; do
		build_and_package windows "$arch" --format zip -o "$out"
		if command -v makensis >/dev/null 2>&1; then
			build_and_package windows "$arch" --format nsis -o "$out"
		else
			echo "warning: makensis not found; skipped Windows $arch NSIS installer" >&2
		fi
	done
fi

echo "== Output artifacts in $out"
ls -lh "$out"
