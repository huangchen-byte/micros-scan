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

release_tag=${APP_TAG:-}
if [ -z "$release_tag" ] && [ "${GITHUB_REF_TYPE:-}" = "tag" ] && [ -n "${GITHUB_REF_NAME:-}" ]; then
	release_tag=$GITHUB_REF_NAME
fi
if [ -z "$release_tag" ]; then
	release_tag=$(git describe --tags --abbrev=0 2>/dev/null || true)
fi
if [ -z "$release_tag" ]; then
	release_tag=$(git tag --sort=-v:refname 2>/dev/null | head -n 1 || true)
fi
if [ -z "$release_tag" ]; then
	release_tag="v${version}"
fi
release_tag=$(printf '%s' "$release_tag" | tr -d '[:space:]')
case "$release_tag" in
v*|V*) release_tag="v${release_tag#?}" ;;
*) release_tag="v${release_tag}" ;;
esac

out=${out:-"$here/build/release-$version"}
mkdir -p "$out"
out=$(cd "$out" && pwd)

work=$(mktemp -d)
cleanup() { rm -rf "$work"; }
trap cleanup EXIT

echo "== Building Micros Scan ${release_tag} (platforms: $platforms, arches: $arches)"
go build -o "$work/viva-cli" github.com/vivaui/viva/cmd/viva

build_program() {
	local target=$1
	local arch=$2
	local program=$3

	mkdir -p "$(dirname "$program")"

	local cgo_env="$here/build/native-cache/${target}-${arch}/cgo.env"
	local tags=""
	local ldflags="-s -w -X micros-scan/internal/version.Tag=${release_tag}"
	if [ "$target" = "windows" ]; then
		ldflags="${ldflags} -H=windowsgui"
	fi

	(
		if [ -f "$cgo_env" ]; then
			echo "--> [$target/$arch] loading static native engine env: $cgo_env"
			# shellcheck disable=SC1090
			source "$cgo_env"
			tags="native_engine"
		else
			echo "--> [$target/$arch] native engine cgo.env not found at $cgo_env; building without native_engine"
			export CGO_ENABLED=0
		fi

		local build_flags=(-trimpath -ldflags "$ldflags" -o "$program")
		if [ -n "$tags" ]; then
			build_flags=(-tags "$tags" "${build_flags[@]}")
		fi

		if command -v garble >/dev/null 2>&1; then
			echo "--> [$target/$arch] garble build (GOGARBLE=micros-scan)"
			GOOS="$target" GOARCH="$arch" GOGARBLE="micros-scan" \
				garble -literals -tiny build "${build_flags[@]}" ./cmd/micros-scan
		else
			echo "--> [$target/$arch] go build (garble not installed)"
			GOOS="$target" GOARCH="$arch" \
				go build "${build_flags[@]}" ./cmd/micros-scan
		fi
	)

	if [ "$target" = "windows" ]; then
		echo "--> [$target/$arch] embedding Windows icon & version resources"
		go run "$here/tools/patch-winres" \
			-exe "$program" \
			-icon "$here/assets/icon.png" \
			-name "Micros Scan" \
			-version "$version" \
			-publisher "Micros Scan" \
			-file "micros-scan.exe"
	fi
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
