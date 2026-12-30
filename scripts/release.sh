#!/usr/bin/env bash
# the release steps, in order:
#   bump vX.Y.Z    write the version everywhere and the licenses, then commit, tag and push by hand
# ci runs the rest on the tag:
#   build          tarball in dist/, on linux a deb and rpm too
#   sign DIR       sign the files in DIR, write SHA256SUMS and the apt index
#   aur vX.Y.Z     push both packages to the aur, the release has to be public
set -euo pipefail
cd "$(dirname "$0")/.."

key=${SIGNKEY:-808E666A17023046!}
cmd=${1:-} tag=${2:-}
case $cmd in
bump | aur) [[ $tag == v[0-9]* ]] || { echo "usage: $0 $cmd vX.Y.Z" >&2; exit 1; } ;;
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

# goes into the deb, so updates bring new expiry dates and subkeys to apt
pubkey() {
	local fpr=E67627614BDDA9C01076F211F558B2A2512E1295 tmp
	tmp=$(mktemp -d)
	curl -fsS https://codelif.in/codelif.asc | gpg --homedir "$tmp" -q --import
	gpg --homedir "$tmp" --list-keys $fpr >/dev/null
	gpg --homedir "$tmp" --armor --export $fpr
	rm -r "$tmp"
}

build() {
	local version=${VERSION:-$(git describe --tags --match 'v*' --always)} os arch goarch name make=make
	local owner=(--owner=0 --group=0 --numeric-owner)
	os=$(uname -s | tr '[:upper:]' '[:lower:]') arch=$(uname -m)
	[[ $os != freebsd ]] || { make=gmake owner=(--uid 0 --gid 0 --numeric-owner); }
	name=pawbar-$version-$os-$arch

	# go.mod alone, a local go.work is ignored
	GOWORK=off $make pawbar VERSION="$version" GOLDFLAGS="-s -w"
	rm -rf dist && mkdir -p "dist/$name"
	cp -r pawbar LICENSE README.md docs/examples packaging/pawbar.1 packaging/THIRD-PARTY-LICENSES "dist/$name/"
	tar -C dist "${owner[@]}" -czf "dist/$name.tar.gz" "$name"
	rm -r "dist/$name"
	if [[ $os == linux ]]; then
		goarch=${arch/x86_64/amd64} goarch=${goarch/aarch64/arm64}
		pubkey >dist/key.asc
		for f in deb rpm; do
			VERSION=$version GOARCH=$goarch "${NFPM:-nfpm}" package -f packaging/nfpm.yaml -p $f -t dist/
		done
		rm dist/key.asc
	fi
	(cd dist && sha256sum pawbar* >SHA256SUMS)
}

sign() {
	local f
	cd "$tag"
	# newer rpms refuse unsigned packages, ubuntu's rpmsign needs the last two defines
	rpmsign --addsign --define "_openpgp_sign_id $key" --define "_gpg_name $key" \
		--define "__gpg $(command -v gpg)" pawbar-*.rpm >/dev/null
	sha256sum pawbar*.tar.gz pawbar*.deb pawbar*.rpm >SHA256SUMS
	for f in SHA256SUMS pawbar-*.tar.gz; do gpg -u "$key" --yes --armor --detach-sign -o "$f.asc" "$f"; done
	# the release doubles as an apt repo
	apt-ftparchive packages . >Packages
	apt-ftparchive -o APT::FTPArchive::Release::Origin=pawbar release . | gpg -u "$key" --yes --clearsign -o InRelease
}

srcinfo() {
	if command -v makepkg >/dev/null; then
		(cd "$1" && makepkg --printsrcinfo)
	else
		# makepkg wants a writable folder and no root
		docker run --rm -v "$PWD/$1:/p:ro" -w /tmp archlinux:base-devel \
			sh -c 'cp /p/PKGBUILD . && runuser -u nobody -- makepkg --printsrcinfo'
	fi
}

aur() {
	local ver=${tag#v} sums a h p d
	sums=$(gh release download "$tag" -p SHA256SUMS -O -)
	for p in pawbar pawbar-bin; do
		d=dist/aur/$p
		rm -rf $d
		git clone -q "ssh://aur@aur.archlinux.org/$p.git" $d
		git -C $d checkout -q -B master
		cp packaging/aur/$p/PKGBUILD $d/
		grep -qx "pkgver=$ver" $d/PKGBUILD || { echo "$p is not at $ver, run bump" >&2; exit 1; }
		if [[ $p == pawbar-bin ]]; then
			for a in x86_64 aarch64; do
				h=$(awk -v f="pawbar-$tag-linux-$a.tar.gz" '$2 == f { print $1 }' <<<"$sums")
				[[ $h ]] || { echo "no $a tarball in SHA256SUMS" >&2; exit 1; }
				sed -i "s/^sha256sums_$a=.*/sha256sums_$a=('$h' 'SKIP')/" $d/PKGBUILD
			done
		fi
		srcinfo $d >dist/aur/$p.SRCINFO
		mv dist/aur/$p.SRCINFO $d/.SRCINFO
		git -C $d add PKGBUILD .SRCINFO
		git -C $d diff --cached --quiet && { echo "$p is already at $ver"; continue; }
		# ci has no git identity, keep the one from the last commit
		git -C $d config user.name >/dev/null || git -C $d config user.name "$(git -C $d log -1 --format=%an)"
		git -C $d config user.email >/dev/null || git -C $d config user.email "$(git -C $d log -1 --format=%ae)"
		git -C $d commit -q -S"$key" -m "chore: update to $ver"
		git -C $d push -q origin master
		echo "pushed $p $ver"
	done
}

case $cmd in
bump)
	echo "$tag" >VERSION
	sed -i "s/^\(Version: *\).*/\1${tag#v}/" packaging/rpm/pawbar.spec
	sed -i "s/^pkgver=.*/pkgver=${tag#v}/; s/^pkgrel=.*/pkgrel=1/" packaging/aur/*/PKGBUILD
	sed -i "s/^\(DISTVERSION=\t\).*/\1${tag#v}/" packaging/freebsd/Makefile
	licenses
	[[ -f packaging/notes/$tag.md ]] || echo "no packaging/notes/$tag.md, the notes will be made from the commits"
	;;
build | sign | aur) $cmd ;;
*) sed -n '2,7s/^# //p' "$0" >&2; exit 1 ;;
esac
