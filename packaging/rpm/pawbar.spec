# copr builds this from the release tag. go and cargo download their
# dependencies, so the project needs network access turned on
Name:           pawbar
Version:        0.2.1
Release:        1%{?dist}
Summary:        Status bar made of kitty windows
License:        BSD-3-Clause
URL:            https://github.com/nekorg/pawbar
Source0:        %{url}/archive/refs/tags/v%{version}/pawbar-%{version}.tar.gz

# the panel holder only has syscall stubs for these two
ExclusiveArch:  x86_64 aarch64

BuildRequires:  make
BuildRequires:  gcc
BuildRequires:  binutils
BuildRequires:  git-core
BuildRequires:  golang >= 1.25.6
BuildRequires:  cargo
BuildRequires:  rust >= 1.85
BuildRequires:  dbus-daemon
BuildRequires:  font(dejavusans)
BuildRequires:  font(dejavusansmono)
# the text tests ask kitty for its font
BuildRequires:  kitty
# dlopened at runtime, so nothing generates these
BuildRequires:  libfreetype.so.6()(64bit)
BuildRequires:  libfontconfig.so.1()(64bit)
BuildRequires:  libharfbuzz.so.0()(64bit)
Requires:       libfreetype.so.6()(64bit)
Requires:       libfontconfig.so.1()(64bit)
Requires:       libharfbuzz.so.0()(64bit)
Requires:       kitty >= 0.42.2

Suggests:       /usr/bin/slangc
Suggests:       ddcutil
Suggests:       upower
Suggests:       power-profiles-daemon
Suggests:       NetworkManager
Suggests:       bluez
Suggests:       pipewire-pulseaudio
Suggests:       xdg-desktop-portal
Suggests:       /usr/bin/notify-send

%description
pawbar is a status bar for Wayland and X11. The bar, its menus and its tooltips
are kitty windows.

%prep
%autosetup

%build
%make_build VERSION=v%{version} GOLDFLAGS="-B gobuildid"

%install
%make_install PREFIX=%{_prefix}

%check
make test

%files
%license LICENSE packaging/THIRD-PARTY-LICENSES
%doc README.md docs/examples
%{_bindir}/pawbar
%{_mandir}/man1/pawbar.1*

%changelog
