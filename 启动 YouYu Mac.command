#!/bin/zsh
set -eu
cd "${0:A:h}"
installed=/Applications/YouYu.app
built="$PWD/mac-builds/YouYu.app"
if [[ -x "$installed/Contents/MacOS/YouYu" && ! "$built/Contents/MacOS/YouYu" -nt "$installed/Contents/MacOS/YouYu" ]]; then
  exec /usr/bin/open "$installed"
fi
if [[ -x "$built/Contents/MacOS/YouYu" ]]; then
  exec /usr/bin/open "$built"
fi
exec npm run mac
