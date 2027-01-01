#!/bin/sh
# Shared by all sandboxes of the app, so that a second start finds the
# running one instead of starting twice with the same profile.
export TMPDIR="$XDG_RUNTIME_DIR/app/$FLATPAK_ID"
# zypak lets Chromium's own sandbox work inside the one of Flatpak.
exec zypak-wrapper /app/helium/helium "$@"
