#!/bin/sh
set -e
# a copy, so apt still has the key after pawbar is removed
install -Dm644 /usr/share/pawbar/key.asc /etc/apt/keyrings/pawbar.asc
