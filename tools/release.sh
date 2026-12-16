#!/usr/bin/env bash
# Cross-platform build and package script for Micros Scan (Windows + Linux).
#
# Usage:
#   bash tools/release.sh [--platforms linux,windows] [--arch amd64|arm64] [--out DIR]
set -euo pipefail

here=$(cd "$(dirname "$0")/.." && pwd)
cd "$here"

platforms="linux,windows"
arches="amd64,arm64"
out=""

while [ $# -gt 0 ]; do
	case "$1" in
	--platforms) platforms=$2; shift 2 ;;
	--arch) arches=$2; shift 2 ;;
	--out) out=$2; shift 2 ;;
	-h|--help)
		echo "Usage: bash tools/release.sh [--platforms linux,windows] [--arch amd64,arm64] [--out DIR]"
		exit 0
		;;
	*)
		echo "unknown argument: $1" >&2
		exit 2
		;;
	esac
done

want_platform() {
	case ",$platforms," in
	*",$1,"*) return 0 ;;
	*) return 1 ;;
	esac
}

want_arch() {
	case ",$arches," in
	*",$1,"*) return 0 ;;
	*) return 1 ;;
	esac
}

for p in ${platforms//,/ }; do
	case "$p" in
	linux|windows) ;;
	*) echo "unknown platform: $p (expected: linux, windows)" >&2; exit 2 ;;
	esac
done

for a in ${arches//,/ }; do
	case "$a" in
	amd64|arm64) ;;
	*) echo "unknown arch: $a (expected: amd64, arm64)" >&2; exit 2 ;;
	esac
done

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

echo "== Building Micros Scan v$version (platforms: $platforms, arches: $arches)"
go build -o "$work/viva-cli" github.com/vivaui/viva/cmd/viva

build_program() {
	local target=$1
	local arch=$2
	local program=$3

	local libname="libwechat_qrcode_bridge.so"
	if [ "$target" = "windows" ]; then
		libname="wechat_qrcode_bridge.dll"
	fi

	local prebuilt="$here/internal/recognizer/wechat/prebuilt/${target}_${arch}/${libname}"
	local build_args=(--target "$target" --arch "$arch" -o "$program")
	if [ -f "$prebuilt" ]; then
		echo "--> [$target/$arch] embedding native bridge: $prebuilt"
		build_args+=(-tags embed_bridge)
	else
		echo "--> [$target/$arch] prebuilt bridge not found at $prebuilt; building without embed_bridge"
	fi

	echo "--> [$target/$arch] viva build"
	"$work/viva-cli" build "${build_args[@]}"
}

build_and_package() {
	local target=$1
	local arch=$2
	shift 2

	local program="$work/program-$target-$arch/micros-scan"
	if [ "$target" = "windows" ]; then
		program="${program}.exe"
	fi

	build_program "$target" "$arch" "$program"

	echo "--> [$target/$arch] viva package ($*)"
	"$work/viva-cli" package --target "$target" --arch "$arch" --program "$program" "$@"
}

if want_platform linux; then
	echo "== Linux"
	for arch in amd64 arm64; do
		if want_arch "$arch"; then
			build_and_package linux "$arch" --format tar.gz,deb,rpm -o "$out"
		fi
	done
fi

if want_platform windows; then
	echo "== Windows"
	for arch in amd64 arm64; do
		if want_arch "$arch"; then
			program="$work/program-windows-$arch/micros-scan.exe"
			build_program windows "$arch" "$program"

			portable="$out/micros-scan-${version}-windows-${arch}.exe"
			cp "$program" "$portable"
			echo "--> [windows/$arch] portable single-file exe: $portable"

			if command -v makensis >/dev/null 2>&1; then
				echo "--> [windows/$arch] viva package (--format nsis -o $out)"
				"$work/viva-cli" package --target windows --arch "$arch" --program "$program" --format nsis -o "$out"
			else
				echo "warning: makensis not found; skipped Windows $arch NSIS installer" >&2
			fi
		fi
	done
fi

echo "== Output artifacts in $out"
ls -lh "$out"
