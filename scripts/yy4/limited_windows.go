// Run only the disposable Windows GUI checks as a standard user. GitHub's
// Windows VMs start jobs as administrators with UAC disabled. Never change
// the account or machine policy. Exercise the default desktop launch and
// per-user installer even when the runner already has an elevated token.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// An elevated runner can have an Administrators-only default ACL. After
// dropping that group, even an anonymous pipe cannot open its own read end.
// Limit new objects created by this test child to its user and LocalSystem.
func privateTestObjects(limited windows.Token) error {
	user, err := limited.GetTokenUser()
	if err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;SY)(A;;GA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return err
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	err = windows.SetTokenInformation(limited, windows.TokenDefaultDacl, (*byte)(unsafe.Pointer(&acl)), uint32(unsafe.Sizeof(acl)))
	runtime.KeepAlive(sd)
	return err
}

func run() error {
	if os.Getenv("GITHUB_ACTIONS") != "true" || len(os.Args) != 2 {
		return fmt.Errorf("requires an Actions desktop check")
	}
	switch os.Args[1] {
	case "install", "check", "product", "hibernate", "published-install", "published-uninstall", "published-legacy":
	default:
		return fmt.Errorf("unknown desktop check")
	}
	if os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("GITHUB_REPOSITORY") != "fishknowsss/YouYu" {
		return fmt.Errorf("hosted only")
	}
	cmd := exec.Command("python", "../../scripts/yy4/winbench.py")
	if os.Args[1] == "product" {
		cmd = exec.Command("node", "../../scripts/yy4/pet.mjs")
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(), "YOUYU_CI_STANDARD_USER=1")
	if windows.GetCurrentProcessToken().IsElevated() {
		var current, limited windows.Token
		// The restricted handle inherits these access rights. Starting our
		// own reduced child also requires assigning it as the primary token.
		const access = windows.TOKEN_DUPLICATE | windows.TOKEN_QUERY | windows.TOKEN_ASSIGN_PRIMARY | windows.TOKEN_ADJUST_DEFAULT
		if err := windows.OpenProcessToken(windows.CurrentProcess(), access, &current); err != nil {
			return err
		}
		defer current.Close()
		const disableMaxPrivilege, luaToken = 1, 4
		restrict := windows.NewLazySystemDLL("advapi32.dll").NewProc("CreateRestrictedToken")
		ok, _, err := restrict.Call(uintptr(current), disableMaxPrivilege|luaToken, 0, 0, 0, 0, 0, 0, uintptr(unsafe.Pointer(&limited)))
		if ok == 0 {
			return err
		}
		defer limited.Close()
		if limited.IsElevated() {
			return fmt.Errorf("Windows refused to drop administrator privileges")
		}
		if err := privateTestObjects(limited); err != nil {
			return fmt.Errorf("configure restricted test object defaults: %w", err)
		}
		cmd.SysProcAttr = &syscall.SysProcAttr{Token: syscall.Token(limited)}
		fmt.Println("Running Windows desktop acceptance with reduced privileges")
	}
	return cmd.Run()
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "Windows desktop acceptance:", err)
		os.Exit(1)
	}
}
