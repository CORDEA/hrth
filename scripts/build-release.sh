#!/bin/sh
# Build standalone release binaries for every supported platform.
#
#   scripts/build-release.sh v0.1.0
#
# Binaries and a SHA256SUMS file are written to dist/. No cgo is needed, so
# every target builds from any host.
set -eu

version=${1:-}
case $version in
v[0-9]*) ;;
*)
	echo "usage: $0 vMAJOR.MINOR.PATCH" >&2
	exit 2
	;;
esac

cd "$(dirname "$0")/.."
out=dist
rm -rf "$out"
mkdir -p "$out"

for target in darwin/arm64 darwin/amd64 linux/arm64 linux/amd64 windows/amd64; do
	os=${target%/*}
	arch=${target#*/}
	ext=
	[ "$os" = windows ] && ext=.exe
	name="hrth_${version#v}_${os}_${arch}${ext}"
	echo "building $name"
	CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build \
		-trimpath \
		-ldflags "-s -w -X github.com/CORDEA/hrth/internal/cli.version=$version" \
		-o "$out/$name" ./cmd/hrth
done

cd "$out"
if command -v sha256sum >/dev/null 2>&1; then
	sha256sum hrth_* >SHA256SUMS
else
	shasum -a 256 hrth_* >SHA256SUMS
fi
echo "wrote $(pwd)"
