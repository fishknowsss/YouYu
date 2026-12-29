//go:build darwin

package main

/*
#cgo CFLAGS: -mmacosx-version-min=14 -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework Security
#include <stdlib.h>
const char *YYHostHash(void);
const char *YYTunnelCall(const char *operation, int mixedPort, int dnsPort, int childPid, const char *label, const char *hash);
void YYTunnelClose(void);
*/
import "C"
import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

var tunnelMu sync.Mutex
var tunnelHelperDigest, tunnelHelperCDHash string

const tunnelName = "studio.youyu.mac.tunnel"

func hostHash() string {
	h := C.YYHostHash()
	if h == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(h))
	return C.GoString(h)
}

func validCodeHash(s string) bool {
	if len(s) != 40 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil && s == strings.ToLower(s)
}

const tunnelID = tunnelName + ".v3"
const tunnelHome = "/Library/PrivilegedHelperTools/" + tunnelID
const tunnelPlist = "/Library/LaunchDaemons/" + tunnelID + ".plist"

const tunnelManifest = `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>Label</key><string>$label</string>
<key>ProgramArguments</key><array><string>$dest/service</string></array>
<key>MachServices</key><dict><key>$label</key><true/></dict>
<key>ThrottleInterval</key><integer>1</integer>
<key>ProcessType</key><string>Interactive</string>
</dict></plist>`

func tunnelLabel(_ string) string { return tunnelID }

// Keep the helper out of the command line. macOS owns the authorization UI.
// Only code from this build is sent; no app paths, settings or URLs enter the shell.
const requestTunnel = `use framework "Foundation"
use scripting additions
set payload to current application's NSFileHandle's fileHandleWithStandardInput()'s readDataToEndOfFile()
set scriptText to (current application's NSString's alloc()'s initWithData:payload encoding:4) as text
do shell script scriptText with administrator privileges with prompt "YouYu 需要安装或更新 TUN 辅助服务。安装后可跨重启使用，可从菜单栏卸载。"`

func tunnelScript(host string, helper []byte, digest string) (string, error) {
	sum := sha256.Sum256(helper)
	if !validCodeHash(host) || len(helper) == 0 || len(helper) > 256*1024 || hex.EncodeToString(sum[:]) != digest {
		return "", errors.New("TUN 服务校验失败，请重新安装 YouYu")
	}
	return tunnelPaths + `
dir=$(/usr/bin/mktemp -d "$base/.youyu.XXXXXXXX")
trap '/bin/rm -f "$dir/service" "$dir/service.plist" "$dir/hosts"; /bin/rmdir "$dir"' EXIT
# stage begin
/usr/bin/base64 -D >"$dir/service" <<'YY_END'
` + base64.StdEncoding.EncodeToString(helper) + `
YY_END
digest=$(/usr/bin/openssl dgst -sha256 -r "$dir/service")
[ "${digest%% *}" = "` + digest + `" ]
/bin/chmod 755 "$dir/service"
/usr/bin/codesign --verify --strict "$dir/service"
echo "` + host + `" >"$dir/hosts"
/bin/cat >"$dir/service.plist" <<YY_END
` + tunnelManifest + `
YY_END
/bin/chmod 644 "$dir/service.plist" "$dir/hosts"
/usr/bin/plutil -lint "$dir/service.plist"
# stage end
/bin/chmod 755 "$dir"
rollback() {
  if [ -e "$dest.old" ]; then
    [ ! -e "$dest" ] || /bin/mv "$dest" "$dir"
    /bin/mv "$dest.old" "$dest"
  elif [ ! -e "$dir" ]; then
    /bin/mv "$dest" "$dir"
  fi
  if [ -f "$plist.old" ]; then
    /bin/mv -f "$plist.old" "$plist"
  elif [ ! -f "$dir/service.plist" ]; then
    /bin/rm -f "$plist"
  fi
  discard "$dir"
  if [ "$loaded" = 1 ]; then
    /bin/launchctl print "system/$label" >/dev/null 2>&1 || {
      [ "$?" -eq 113 ] && /bin/launchctl bootstrap system "$plist"
    }
  fi
}
trap rollback EXIT
[ "$loaded" = 0 ] || /bin/launchctl bootout "system/$label"
[ ! -f "$plist" ] || /bin/mv "$plist" "$plist.old"
[ ! -d "$dest" ] || /bin/mv "$dest" "$dest.old"
/bin/mv "$dir" "$dest"
/bin/mv "$dest/service.plist" "$plist"
/bin/launchctl bootstrap system "$plist"
trap - EXIT
/bin/rm -f "$plist.old"
discard "$dest.old"
`, nil
}

const tunnelPaths = `set -eu
umask 077
label=` + tunnelID + `
base=/Library/PrivilegedHelperTools
dest="$base/$label"
plist="/Library/LaunchDaemons/$label.plist"
[ -e "$base" ] || /bin/mkdir -m 755 "$base"
for d in "$base" /Library/LaunchDaemons "$dest" "$dest.old"; do
  [ ! -L "$d" ] || exit 1
  if [ -e "$d" ]; then
    [ -d "$d" ] && [ "$(/usr/bin/stat -f '%u:%Lp' "$d")" = '0:755' ] || exit 1
  fi
done
discard() {
  [ -d "$1" ] || return 0
  /bin/rm -f "$1/service" "$1/hosts" "$1/service.plist"
  /bin/rmdir "$1"
}
for f in "$plist" "$plist.old" "$dest"/* "$dest"/.[!.]* "$dest"/..?* "$dest.old"/* "$dest.old"/.[!.]* "$dest.old"/..?*; do
  [ ! -L "$f" ] || exit 1
  [ -e "$f" ] || continue
  [ -f "$f" ] || exit 1
  mode=$(/usr/bin/stat -f '%u:%Lp' "$f")
  case "$f" in
    "$plist"|"$plist.old"|"$dest/service.plist")
      [ "$mode" = '0:644' ] || exit 1
      /usr/bin/cmp -s - "$f" <<YY_END
` + tunnelManifest + `
YY_END
      ;;
    */service)
      [ "$mode" = '0:755' ] || exit 1
      /usr/bin/codesign --verify --strict -R='identifier "` + tunnelName + `"' "$f" ;;
    */hosts)
      [ "$mode" = '0:644' ] || [ "$mode" = '0:600' ] || exit 1
      /usr/bin/awk 'length != 40 || /[^0-9a-f]/ {exit 1} END {if (NR < 1 || NR > 2) exit 1}' "$f" ;;
    *) exit 1 ;;
  esac
done
if /bin/launchctl print "system/$label" >/dev/null 2>&1; then
  loaded=1
else
  [ "$?" -eq 113 ] || exit 1
  loaded=0
fi
# A stopped replacement keeps the predecessor until bootstrap succeeds.
if [ -d "$dest.old" ]; then
  if [ ! -d "$dest" ] || { [ "$loaded" = 0 ] && [ -f "$plist.old" ] &&
       [ -f "$dest.old/service" ] && [ -f "$dest.old/hosts" ]; }; then
    discard "$dest"
    /bin/mv "$dest.old" "$dest"
  else
    discard "$dest.old"
  fi
fi
[ ! -f "$plist.old" ] || /bin/mv -f "$plist.old" "$plist"
`

// Never reinstall on a transient XPC failure. Only a confirmed mismatch
// between the installed build and this foreground client requires consent.
func tunnelCompatible(ctx context.Context, host string) (bool, error) {
	loaded, err := tunnelServiceState(ctx, host)
	if err != nil || !loaded {
		return loaded, err
	}
	return tunnelFilesMatch(tunnelHome, host, tunnelHelperDigest)
}

func tunnelFilesMatch(home, host, digest string) (bool, error) {
	installed, err := os.ReadFile(filepath.Join(home, "service"))
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, errors.New("无法确认 TUN 服务版本")
	}
	sum := sha256.Sum256(installed)
	if hex.EncodeToString(sum[:]) != digest {
		return false, nil
	}
	data, err := os.ReadFile(filepath.Join(home, "hosts"))
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, errors.New("无法确认 TUN 服务授权")
	}
	for _, h := range strings.Fields(string(data)) {
		if host == h {
			return true, nil
		}
	}
	return false, nil
}

func tunnelServiceState(ctx context.Context, host string) (bool, error) {
	if !validCodeHash(host) {
		return false, errors.New("无法校验 TUN 身份")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	err := exec.CommandContext(ctx, "/bin/launchctl", "print", "system/"+tunnelLabel(host)).Run()
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if err == nil {
		return true, nil
	}
	// launchctl error 113 means "Could not find specified service".
	if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 113 {
		return false, nil
	}
	return false, errors.New("无法确认 TUN 服务状态，请稍后重试")
}

func tunnelRegistration() int {
	loaded, err := tunnelServiceState(context.Background(), hostHash())
	if err != nil {
		return -1
	}
	if loaded {
		return 1
	}
	// An interrupted bootout can leave only the on-disk registration.
	for _, path := range []string{tunnelHome, tunnelPlist, tunnelHome + ".old", tunnelPlist + ".old"} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			return -1
		}
	}
	return 0
}

// The service outlives its relay. Only a confirmed missing grant can
// justify a password prompt. A launchctl failure alone cannot.
func ensureTunnelService(ctx context.Context, probe func() error, loaded func() (bool, error), install func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if probe() == nil {
		return ctx.Err()
	}
	present, err := loaded()
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if present {
		// The previous XPC owner may still be detaching after a restart.
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	} else if err = install(); err != nil {
		return err
	}
	return probe()
}

func tunnelCheckCleanup(host string) string {
	if !validCodeHash(host) {
		return "exit 1"
	}
	return tunnelPaths + `
[ "$loaded" = 0 ] || /bin/launchctl bootout "system/$label"
/bin/rm -f "$plist"
discard "$dest"
`
}

func requestTunnelRegistration(ctx context.Context, host string, remove bool) error {
	var script string
	if remove {
		if verifyWindow && !liveNetworkCheck {
			return errors.New("验收窗口不能卸载 TUN 服务")
		}
		script = tunnelCheckCleanup(host)
	} else {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		path := filepath.Join(filepath.Dir(exe), "../Library/LaunchServices", tunnelName)
		fi, err := os.Lstat(path)
		if err != nil || !fi.Mode().IsRegular() || fi.Size() > 256*1024 {
			return errors.New("未找到可信的 TUN 服务")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return errors.New("无法读取 TUN 服务")
		}
		script, err = tunnelScript(host, data, tunnelHelperDigest)
		if err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	prompt := requestTunnel
	if remove {
		prompt = strings.Replace(prompt, "安装或更新 TUN 辅助服务。安装后可跨重启使用，可从菜单栏卸载。", "卸载本机 TUN 辅助服务。", 1)
	}
	command := exec.CommandContext(ctx, "/usr/bin/osascript", "-e", prompt)
	command.Stdin = strings.NewReader(script)
	command.Dir = "/"
	command.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin"}
	if out, err := command.CombinedOutput(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if strings.Contains(string(out), "(-128)") {
			return errors.New("已取消 TUN 授权")
		}
		return errors.New("TUN 未获授权或服务加载失败，请重试")
	}
	if remove {
		if loaded, err := tunnelServiceState(ctx, host); err != nil || loaded {
			return errors.New("无法确认 TUN 已移除")
		}
	}
	return nil
}

func trustNextHost(next string) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	host := hostHash()
	if ok, err := tunnelCompatible(ctx, host); !ok || err != nil {
		return
	}
	defer closeTunnel()
	for range 2 {
		if tunnelRPC(ctx, host, "successor:"+next, biz.TunnelTarget{}) == nil {
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
}

func tunnelCall(op string, target biz.TunnelTarget) error {
	return tunnelCallContext(context.Background(), op, target)
}

func tunnelCallContext(ctx context.Context, op string, target biz.TunnelTarget) error {
	tunnelMu.Lock()
	defer tunnelMu.Unlock()
	host := hostHash()
	if !validCodeHash(host) || !validCodeHash(tunnelHelperCDHash) {
		return errors.New("无法校验 TUN 身份")
	}
	switch op {
	case "authorize":
		if verifyWindow && !liveNetworkCheck {
			return errors.New("当前应用无法授权 TUN")
		}
		return ensureTunnelService(ctx,
			func() error { return tunnelRPC(ctx, host, "probe", biz.TunnelTarget{}) },
			func() (bool, error) { return tunnelCompatible(ctx, host) },
			func() error { return requestTunnelRegistration(ctx, host, false) })
	case "unregister-check":
		if !liveNetworkCheck {
			return errors.New("仅允许清理隔离验收服务")
		}
		fallthrough
	case "uninstall":
		return requestTunnelRegistration(ctx, host, true)
	case "probe", "start", "status", "stop":
	default:
		return errors.New("不支持的 TUN 操作")
	}
	if op == "start" && (target.ProcessID == 0 || target.ProcessID > 1<<31-1 || target.MixedPort < 1024 || target.MixedPort > 65535 || target.DNSPort < 1024 || target.DNSPort > 65535 || target.MixedPort == target.DNSPort) {
		return errors.New("TUN 目标端口或进程无效")
	}
	return tunnelRPC(ctx, host, op, target)
}

func tunnelRPC(ctx context.Context, host, op string, target biz.TunnelTarget) error {
	if op != "stop" && ctx.Err() != nil {
		return ctx.Err()
	}
	if op == "start" || op == "status" {
		closed := make(chan struct{})
		stopWatch := context.AfterFunc(ctx, func() {
			C.YYTunnelClose()
			close(closed)
		})
		// A late cancellation must never close the next operation's XPC session.
		defer func() {
			if !stopWatch() {
				<-closed
			}
		}()
	}
	method := C.CString(op)
	defer C.free(unsafe.Pointer(method))
	label := C.CString(tunnelLabel(host))
	defer C.free(unsafe.Pointer(label))
	hash := C.CString(tunnelHelperCDHash)
	defer C.free(unsafe.Pointer(hash))
	msg := C.YYTunnelCall(method, C.int(target.MixedPort), C.int(target.DNSPort), C.int(target.ProcessID), label, hash)
	if op != "stop" && ctx.Err() != nil {
		if msg != nil {
			C.free(unsafe.Pointer(msg))
		}
		return ctx.Err()
	}
	if msg == nil {
		return nil
	}
	defer C.free(unsafe.Pointer(msg))
	return errors.New(C.GoString(msg))
}

// YYTunnelClose is thread-safe in Client.m and must NOT wait on tunnelMu so
// exit or cancellation can immediately interrupt a blocked 20s XPC call.
func closeTunnel() { C.YYTunnelClose() }
