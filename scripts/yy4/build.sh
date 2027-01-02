set -euo pipefail
if test "$RUNNER_OS" = Windows; then
 mkdir -p "$RUNNER_TEMP/tools"
 cp /c/Windows/System32/tar.exe "$RUNNER_TEMP/tools/"
 export PATH="$(cygpath -u "$RUNNER_TEMP")/tools:$PATH"
fi
test "$RUNNER_ENVIRONMENT" = github-hosted
test "$GITHUB_REPOSITORY" = fishknowsss/YouYu
script="$PWD/scripts/yy4"
apps="$RUNNER_TEMP/apps"
mkdir -p "$apps"
npm ci --no-audit --no-fund
(cd native/mygo && go mod download)
if test -d native/mygo/.cache/runtime; then
 npm run validate:mihomo
else
 npm run build:core
fi
unset GH_TOKEN
dest="$RUNNER_TEMP/frames"
mkdir -p "$dest"
py=python3
if test "$RUNNER_OS" = Windows; then py=python;fi
cp "$script/seed_test.go" native/mygo/internal/biz/bench_phase2_test.go
(cd native/mygo && PERF_SEED="$apps/large" go test -v -count=1 -run '^TestCreateBenchData$' ./internal/biz)
rm native/mygo/internal/biz/bench_phase2_test.go
test "$(node -p 'require("./package.json").version')" = 2.6.0
test -z "${YOUYU_NATIVE_UI:-}"
YOUYU_VERIFY_WIN_SNAP=1 npm run test:window:ci 2>&1 | tee "$dest/window.log"
node scripts/yy4/check.mjs 2>&1 | tee "$dest/sdk.log"
grep -q '^--- PASS: TestNativeLoopback ' "$dest/sdk.log"
grep -q '^--- PASS: TestNativeMainSelection ' "$dest/sdk.log"
"$py" "$script/arm.py"
if test "$RUNNER_OS" = Windows; then
  node native/mygo/product/windows.mjs build
  mv native/mygo/.cache/windows "$apps/C"
  go -C native/mygo run ../../scripts/yy4/limited_windows.go check
else
  node native/mygo/product/package.mjs --release
  mv native/mygo/.cache/mac-release "$apps/C"
  codesign --verify --deep --strict "$apps/C/YouYu.app"
  python3 "$script/winbench.py"
fi
