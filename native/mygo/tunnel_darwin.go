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

func tunnelLabel(host string) string { return tunnelName + ".v2." + host }

// Keep the helper out of the command line. macOS owns the authorization UI.
// Only code from this build is sent; no app paths, settings or URLs enter the shell.
const requestTunnel = `use framework "Foundation"
use scripting additions
set payload to current application's NSFileHandle's fileHandleWithStandardInput()'s readDataToEndOfFile()
set scriptText to (current application's NSString's alloc()'s initWithData:payload encoding:4) as text
do shell script scriptText with administrator privileges with prompt "YouYu 需要授权本次开机期间的 TUN 服务。"`

func tunnelScript(host string, helper []byte, digest string) (string, error) {
	sum := sha256.Sum256(helper)
	if !validCodeHash(host) || len(helper) == 0 || len(helper) > 256*1024 || hex.EncodeToString(sum[:]) != digest {
		return "", errors.New("TUN 服务校验失败，请重新安装 YouYu")
	}
	// launchd receives a root-owned, boot-scoped copy. The service never
	// executes code from the app directory, including after an app update.
	return `set -eu
umask 077
cd /private/var/run
label=` + tunnelLabel(host) + `
if /bin/launchctl print "system/$label" >/dev/null 2>&1; then exit 0; fi
dir="/private/var/run/$label"
if [ -d "$dir" ]; then
  [ ! -L "$dir" ] && [ "$(/usr/bin/stat -f '%u:%Lp' "$dir")" = '0:700' ] || exit 1
  /bin/rm -f "$dir/service" "$dir/service.plist"
  /bin/rmdir "$dir"
fi
/bin/mkdir -m 700 "$dir"
trap '/bin/rm -f "$dir/service" "$dir/service.plist"; /bin/rmdir "$dir"' EXIT
/usr/bin/base64 -D >"$dir/service" <<'YY_END'
` + base64.StdEncoding.EncodeToString(helper) + `
YY_END
digest=$(/usr/bin/openssl dgst -sha256 -r "$dir/service")
[ "${digest%% *}" = "` + digest + `" ]
/bin/chmod 500 "$dir/service"
/usr/bin/codesign --verify --strict "$dir/service"
/bin/cat >"$dir/service.plist" <<YY_END
<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>Label</key><string>$label</string>
<key>ProgramArguments</key><array><string>$dir/service</string><string>` + host + `</string></array>
<key>MachServices</key><dict><key>$label</key><true/></dict>
<key>ProcessType</key><string>Interactive</string>
</dict></plist>
YY_END
/bin/launchctl bootstrap system "$dir/service.plist"
trap - EXIT
`, nil
}

func tunnelRegistered(host string) bool {
	if !validCodeHash(host) {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "/bin/launchctl", "print", "system/"+tunnelLabel(host)).Run() == nil
}

func tunnelRegistration() int {
	if tunnelRegistered(hostHash()) {
		return 1
	}
	return 0
}

func authorizeTunnel(ctx context.Context, host string, remove bool) error {
	if verifyWindow && !liveNetworkCheck || !validCodeHash(host) || !validCodeHash(tunnelHelperCDHash) {
		return errors.New("当前应用无法授权 TUN")
	}
	var script string
	if remove {
		if !liveNetworkCheck {
			return errors.New("仅允许清理隔离验收服务")
		}
		script = `set -eu
label=` + tunnelLabel(host) + `
/bin/launchctl bootout "system/$label"
dir="/private/var/run/$label"
[ ! -L "$dir" ] && [ "$(/usr/bin/stat -f '%u:%Lp' "$dir")" = '0:700' ] || exit 1
/bin/rm -f "$dir/service" "$dir/service.plist"
/bin/rmdir "$dir"
`
	} else {
		if tunnelRegistered(host) {
			return nil
		}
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
	command := exec.CommandContext(ctx, "/usr/bin/osascript", "-e", requestTunnel)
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
	if tunnelRegistered(host) == remove {
		return errors.New("无法确认 TUN 服务状态")
	}
	return nil
}

func tunnelCall(op string, target biz.TunnelTarget) error {
	return tunnelCallContext(context.Background(), op, target)
}

func tunnelCallContext(ctx context.Context, op string, target biz.TunnelTarget) error {
	tunnelMu.Lock()
	defer tunnelMu.Unlock()
	host := hostHash()
	if op == "authorize" || op == "unregister-check" {
		return authorizeTunnel(ctx, host, op == "unregister-check")
	}
	if !validCodeHash(host) || !validCodeHash(tunnelHelperCDHash) || (op != "start" && op != "status" && op != "stop") {
		return errors.New("无法校验 TUN 身份")
	}
	if op == "start" && (target.ProcessID == 0 || target.ProcessID > 1<<31-1 || target.MixedPort < 1024 || target.MixedPort > 65535 || target.DNSPort < 1024 || target.DNSPort > 65535 || target.MixedPort == target.DNSPort) {
		return errors.New("TUN 目标端口或进程无效")
	}
	if op != "stop" {
		if err := ctx.Err(); err != nil {
			return err
		}
		stopWatch := context.AfterFunc(ctx, func() { C.YYTunnelClose() })
		defer stopWatch()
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
