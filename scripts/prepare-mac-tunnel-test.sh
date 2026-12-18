#!/bin/bash
set -euo pipefail
root="${RUNNER_TEMP:?}/relay-check"
mkdir -m 700 "$root"
app="$root/YouYu.app"
ditto native/mygo/.cache/mac-release/YouYu.app "$app"
service="$app/Contents/Library/LaunchServices/studio.youyu.mac.tunnel"
"$service" --check-core
digest="$(shasum -a 256 "$service" | cut -d' ' -f1)"
hash="$(codesign -dv --verbose=4 "$service" 2>&1 | sed -n 's/^CDHash=//p')"
[[ "$digest" =~ ^[0-9a-f]{64}$ && "$hash" =~ ^[0-9a-f]{40}$ ]]
# go test supplies its own main. The application globals belong to the package under test.
pkg="$(go -C native/mygo list -f '{{.ImportPath}}' .)"
go -C native/mygo test -c -tags youyuhosted -o "$app/Contents/MacOS/YouYu" -ldflags "-X ${pkg}.tunnelHelperDigest=$digest -X ${pkg}.tunnelHelperCDHash=$hash" .
codesign --force --options runtime --sign - --timestamp=none "$app"
codesign --verify --strict --deep "$app"
cmp "$service" native/mygo/.cache/mac-release/YouYu.app/Contents/Library/LaunchServices/studio.youyu.mac.tunnel
cmp "$app/Contents/Resources/mihomo" native/mygo/.cache/mac-release/YouYu.app/Contents/Resources/mihomo
exe="$app/Contents/MacOS/YouYu"
"$exe" -test.list='^TestHostedMacIdentity$' | grep -Fx TestHostedMacIdentity
"$exe" -test.v -test.run='^TestHostedMacIdentity$'
