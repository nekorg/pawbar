#!/usr/bin/env bash
# the release steps, in order:
#   bump vX.Y.Z    write VERSION, the spec's version and the licenses, then commit, tag and push by hand
#   build          tarball, deb and rpm in dist/, ci runs this on the tag
#   sign vX.Y.Z    check and sign the draft release ci made
#   aur vX.Y.Z     stage the aur commits in dist/aur, pushing is up to you
set -euo pipefail
cd "$(dirname "$0")/.."

key=${SIGNKEY:-808E666A17023046!}
cmd=${1:-} tag=${2:-}
case $cmd in
bump | sign | aur) [[ $tag == v[0-9]* ]] || { echo "usage: $0 $cmd vX.Y.Z" >&2; exit 1; } ;;
esac

# the license texts of everything linked into the binary, same texts once
licenses() {
	local tmp a t name dir top f sum out=packaging/THIRD-PARTY-LICENSES
	export GOWORK=off LC_ALL=C
	tmp=$(mktemp -d)
	add() {
		sum=$(tr -d '\r' <"$2" | sha256sum | cut -c1-64)
		tr -d '\r' <"$2" >"$tmp/$sum.text"
		echo "$1" >>"$tmp/$sum.names"
	}
	go mod download
	for a in amd64 arm64; do
		GOARCH=$a CGO_ENABLED=1 go list -tags kittyonly,netgo -deps \
			-f '{{with .Module}}{{if not .Main}}{{.Path}} {{$.Dir}} {{.Dir}}{{end}}{{end}}' .
	done | sort -u >"$tmp/go"
	# a package can sit below a license of its own
	while read -r name dir top; do
		while :; do
			for f in $(find "$dir" -maxdepth 1 -type f -iregex '.*/\(licen[sc]e\|copying\|notice\)[^/]*'); do add "$name" "$f"; done
			[[ $dir == "$top" ]] && break
			dir=$(dirname "$dir")
		done
	done <"$tmp/go"

	cargo fetch -q --locked --manifest-path native/resvg/Cargo.toml
	for t in x86_64 aarch64; do
		cargo tree --locked --manifest-path native/resvg/Cargo.toml -e normal --prefix none \
			--target $t-unknown-linux-gnu --format '{p}'
	done | awk '$1 != "pawbar-resvg" { print $1, substr($2, 2) }' | sort -u >"$tmp/rust"
	while read -r name dir; do
		dir=$(echo "${CARGO_HOME:-$HOME/.cargo}"/registry/src/*/"$name-$dir")
		# mit is enough where there's a choice
		f=$(find "$dir" -maxdepth 1 -iname 'license-mit*')
		[[ $f ]] || f=$(find "$dir" -maxdepth 1 -iname 'licen[sc]e*')
		[[ $f ]] || { echo "no license in $dir" >&2; exit 1; }
		add "$name" "$f"
		# std has the same authors and text
		[[ $name != bitflags ]] || add "the Rust standard library" "$f"
	done <"$tmp/rust"
	add "the Go standard library" "$(go list -m -f '{{.Dir}}' golang.org/x/sys)/LICENSE"

	for name in $(cut -d' ' -f1 "$tmp/go" "$tmp/rust" | sort -u); do
		grep -qx "$name" "$tmp"/*.names || { echo "no license for $name" >&2; exit 1; }
	done
	{
		echo "The pawbar binary contains code from these projects."
		for f in "$tmp"/*.names; do
			sort -u -o "$f" "$f"
			echo "$(head -1 "$f")|$f"
		done | sort | while IFS='|' read -r _ f; do
			printf '\n%s\n' "$(printf '=%.0s' {1..80})"
			cat "$f"
			echo
			cat "${f%.names}.text"
		done
	} >$out
	rm -rf "$tmp"
}

build() {
	local version=${VERSION:-$(git describe --tags --match 'v*' --always)} arch goarch name
	arch=$(uname -m)
	goarch=${arch/x86_64/amd64} goarch=${goarch/aarch64/arm64}
	name=pawbar-$version-linux-$arch

	# go.mod alone, a local go.work is ignored
	GOWORK=off make pawbar VERSION="$version" GOLDFLAGS="-s -w"
	rm -rf dist && mkdir -p "dist/$name"
	cp -r pawbar LICENSE README.md docs/examples packaging/pawbar.1 packaging/THIRD-PARTY-LICENSES "dist/$name/"
	tar -C dist --owner=0 --group=0 --numeric-owner -czf "dist/$name.tar.gz" "$name"
	rm -r "dist/$name"
	for f in deb rpm; do
		VERSION=$version GOARCH=$goarch "${NFPM:-nfpm}" package -f packaging/nfpm.yaml -p $f -t dist/
	done
	(cd dist && sha256sum pawbar* >SHA256SUMS)
}

# the signed rpms no longer match their attestations, those cover what ci built
sign() {
	local repo f
	rm -rf dist/sign && mkdir -p dist/sign
	gh release download "$tag" -D dist/sign
	repo=$(gh repo view --json nameWithOwner -q .nameWithOwner)
	cd dist/sign
	sha256sum -c SHA256SUMS
	for f in pawbar*.tar.gz pawbar*.deb pawbar*.rpm; do gh attestation verify "$f" --repo "$repo" >/dev/null; done
	# newer rpms refuse unsigned packages
	rpmsign --addsign --define "_openpgp_sign_id $key" pawbar-*.rpm >/dev/null
	sha256sum pawbar*.tar.gz pawbar*.deb pawbar*.rpm >SHA256SUMS
	for f in SHA256SUMS pawbar-*.tar.gz; do gpg -u "$key" --yes --armor --detach-sign -o "$f.asc" "$f"; done
	gh release upload "$tag" SHA256SUMS ./*.asc pawbar-*.rpm --clobber
}

aur() {
	local ver=${tag#v} sums a h p d
	sums=$(gh release download "$tag" -p SHA256SUMS -O -)
	for a in x86_64 aarch64; do
		h=$(awk -v f="pawbar-$tag-linux-$a.tar.gz" '$2 == f { print $1 }' <<<"$sums")
		[[ $h ]] || { echo "no $a tarball in SHA256SUMS" >&2; exit 1; }
		sed -i "s/^sha256sums_$a=.*/sha256sums_$a=('$h' 'SKIP')/" packaging/aur/pawbar-bin/PKGBUILD
	done
	for p in pawbar pawbar-bin; do
		sed -i "s/^pkgver=.*/pkgver=$ver/; s/^pkgrel=.*/pkgrel=1/" packaging/aur/$p/PKGBUILD
		(cd packaging/aur/$p && makepkg --printsrcinfo >.SRCINFO)
		d=dist/aur/$p
		rm -rf $d
		git clone -q "ssh://aur@aur.archlinux.org/$p.git" $d
		git -C $d checkout -q -B master
		cp packaging/aur/$p/{PKGBUILD,.SRCINFO} $d/
		git -C $d add PKGBUILD .SRCINFO
		git -C $d commit -q -S"$key" -m "chore: update to $ver"
		echo "staged $d, push with: git -C $d push origin master"
	done
}

case $cmd in
bump)
	echo "$tag" >VERSION
	sed -i "s/^\(Version: *\).*/\1${tag#v}/" packaging/rpm/pawbar.spec
	licenses
	;;
build | sign | aur) $cmd ;;
*) sed -n '2,6s/^# //p' "$0" >&2; exit 1 ;;
esac
