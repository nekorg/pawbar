Name:           pawbar
Version:        0.1.2
Release:        1%{?dist}
Summary:        Status bar made of kitty windows
License:        BSD-3-Clause
URL:            https://github.com/nekorg/pawbar
Source0:        %{url}/releases/download/v%{version}/pawbar-v%{version}-vendored.tar.xz
Source1:        %{url}/releases/download/v%{version}/pawbar-v%{version}-vendored.tar.xz.asc
Source2:        pawbar.asc

# the panel holder only has syscall stubs for these two
ExclusiveArch:  x86_64 aarch64

BuildRequires:  make
BuildRequires:  gcc
BuildRequires:  binutils
BuildRequires:  cargo
BuildRequires:  rust >= 1.85
%if 0%{?suse_version}
BuildRequires:  go >= 1.25
BuildRequires:  gpg2
BuildRequires:  dejavu-fonts
%else
BuildRequires:  golang >= 1.25.6
BuildRequires:  gnupg2
BuildRequires:  font(dejavusans)
%endif
# dlopened at runtime, so nothing generates these
BuildRequires:  libfreetype.so.6()(64bit)
BuildRequires:  libfontconfig.so.1()(64bit)
BuildRequires:  libharfbuzz.so.0()(64bit)
Requires:       libfreetype.so.6()(64bit)
Requires:       libfontconfig.so.1()(64bit)
Requires:       libharfbuzz.so.0()(64bit)

Suggests:       kitty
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
pawbar is a status bar for Wayland and X11 whose panels are kitty windows,
drawn from a single Go process.

%prep
gpg --dearmor < %{SOURCE2} > %{_builddir}/pawbar-keyring.gpg
gpgv --keyring %{_builddir}/pawbar-keyring.gpg %{SOURCE1} %{SOURCE0}
%autosetup -n pawbar-v%{version}

%build
%make_build GOLDFLAGS="-B gobuildid"

%install
%make_install PREFIX=%{_prefix}

%check
make test

%files
%license LICENSE
%doc README.md docs/examples
%{_bindir}/pawbar

%changelog
