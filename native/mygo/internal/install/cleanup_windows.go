package install

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	CleanupArgument = "--finish-uninstall"
	cleanupPrefix   = ".youyu-uninstall-"
	// START must wait even for the GUI subsystem build. Only a freshly generated
	// ASCII leaf reaches CMD. The working directory itself is never expanded.
	cleanupLine = `cmd.exe /d /q /e:on /v:off /s /c "start "" /b /wait .\cleanup.exe ` + CleanupArgument + ` & (for /l %i in (1,1,8) do if exist .\cleanup.exe if not exist .\cleanup.exe\ del .\cleanup.exe) & cd .. && rd .\%YOUYU_STAGE%"`
)

var errCleanupIdentity = errors.New("无法确认卸载文件归属，已停止清理")

func newCleanupStage(parent string) (string, error) {
	return newPrivateStage(parent, cleanupPrefix)
}

func newPrivateStage(parent, prefix string) (string, error) {
	info, err := os.Lstat(parent)
	if err != nil || !info.IsDir() || isReparsePoint(parent, info) || !filepath.IsAbs(parent) || len(filepath.VolumeName(parent)) != 2 {
		return "", errCleanupIdentity
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return "", err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	var id [16]byte
	rand.Read(id[:])
	stage := filepath.Join(parent, prefix+hex.EncodeToString(id[:]))
	ptr, err := windows.UTF16PtrFromString(stage)
	if err != nil {
		return "", err
	}
	if err = windows.CreateDirectory(ptr, &sa); err != nil {
		return "", err
	}
	return stage, nil
}

func validCleanupStage(stage string) bool {
	return validPrivateStage(stage, cleanupPrefix)
}

func validPrivateStage(stage, prefix string) bool {
	leaf, ok := strings.CutPrefix(filepath.Base(stage), prefix)
	if !ok || len(leaf) != 32 || strings.ToLower(leaf) != leaf {
		return false
	}
	if _, err := hex.DecodeString(leaf); err != nil {
		return false
	}
	info, err := os.Lstat(stage)
	return err == nil && info.IsDir() && !isReparsePoint(stage, info)
}

func cleanupCommand(stage string) (*exec.Cmd, error) {
	if !validCleanupStage(stage) {
		return nil, errCleanupIdentity
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	shell := filepath.Join(system, "cmd.exe")
	cmd := exec.Command(shell)
	cmd.Dir = stage
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW, CmdLine: cleanupLine}
	cmd.Env = []string{"SystemRoot=" + filepath.Dir(system), "Path=" + system, "ComSpec=" + shell,
		"YOUYU_STAGE=" + filepath.Base(stage), "YOUYU_OWNER=" + strconv.Itoa(os.Getpid())}
	return cmd, nil
}

// Pin a single ordinary file. The owner must remain movable into the private
// directory, but the helper must not be replaceable while CMD opens it.
func openCleanupFile(path string, access, share uint32) (*os.File, error) {
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(ptr, access, share, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, err
	}
	var fi windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(h, &fi) != nil || fi.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_DIRECTORY) != 0 || fi.NumberOfLinks != 1 {
		windows.CloseHandle(h)
		return nil, errCleanupIdentity
	}
	return os.NewFile(uintptr(h), path), nil
}

func copyCleanupHelper(owner, helper string) (guard *os.File, failure error) {
	src, err := openCleanupFile(owner, windows.GENERIC_READ, windows.FILE_SHARE_READ)
	if err != nil {
		return nil, err
	}
	defer src.Close()
	dst, err := os.OpenFile(helper, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil {
		return nil, err
	}
	created, err := dst.Stat()
	if err != nil {
		dst.Close()
		return nil, err
	}
	defer func() {
		if failure != nil {
			discardHelper(helper, created)
		}
	}()
	digest := sha256.New()
	_, writeErr := io.Copy(io.MultiWriter(dst, digest), src)
	if err = errors.Join(writeErr, dst.Close()); err != nil {
		return nil, err
	}
	lock, err := openCleanupFile(helper, windows.GENERIC_READ, windows.FILE_SHARE_READ)
	if err != nil {
		return nil, err
	}
	copyHash := sha256.New()
	info, statErr := lock.Stat()
	if _, err = io.Copy(copyHash, lock); err != nil || statErr != nil || !os.SameFile(created, info) || !bytes.Equal(copyHash.Sum(nil), digest.Sum(nil)) {
		lock.Close()
		return nil, errCleanupIdentity
	}
	return lock, nil
}

func discardHelper(path string, created os.FileInfo) {
	if info, e := os.Lstat(path); e == nil && !isReparsePoint(path, info) && os.SameFile(created, info) {
		_ = removeFileWithRetry(path)
	}
}

func pinCleanupStage(stage string) (windows.Handle, error) {
	ptr, err := windows.UTF16PtrFromString(stage)
	if err != nil {
		return 0, err
	}
	h, err := windows.CreateFile(ptr, windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return 0, err
	}
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(h, &info) != nil || info.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != windows.FILE_ATTRIBUTE_DIRECTORY {
		windows.CloseHandle(h)
		return 0, errCleanupIdentity
	}
	return h, nil
}

type cleanupJob struct {
	cmd     *exec.Cmd
	pipe    io.WriteCloser
	replies chan string
	done    chan struct{}
}

func (j *cleanupJob) expect(line string, timeout time.Duration) error {
	select {
	case reply := <-j.replies:
		if reply != line {
			return errors.New("卸载助手未就绪，请检查系统限制后重试")
		}
		return nil
	case <-time.After(timeout):
		return errors.New("等待卸载助手超时，请稍后重试")
	}
}

func (j *cleanupJob) abort() {
	j.pipe.Close()
	select {
	case <-j.done:
	case <-time.After(1500 * time.Millisecond):
		_ = j.cmd.Process.Kill()
		<-j.done
	}
}

// A successful pipe write alone is insufficient: CMD also holds the read end.
func (j *cleanupJob) send(request, ack string) error {
	if _, err := io.WriteString(j.pipe, request+"\n"); err != nil {
		return errors.New("卸载助手已退出")
	}
	return j.expect(ack, 5*time.Second)
}

func startCleanup(cmd *exec.Cmd) (*cleanupJob, error) {
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, writer, err := os.Pipe()
	if err != nil {
		in.Close()
		return nil, err
	}
	defer writer.Close()
	cmd.Stdout = writer
	if err = cmd.Start(); err != nil {
		out.Close()
		in.Close()
		return nil, errors.New("无法启动卸载助手，请检查系统限制后重试")
	}
	j := &cleanupJob{cmd: cmd, pipe: in, replies: make(chan string, 3), done: make(chan struct{})}
	go func() {
		defer out.Close()
		defer close(j.replies)
		scan := bufio.NewScanner(io.LimitReader(out, 128))
		for i := 0; i < 3 && scan.Scan(); i++ {
			j.replies <- scan.Text()
		}
	}()
	go func() { _ = cmd.Wait(); close(j.done) }()
	return j, nil
}

func prepareCleanup(stage string) (*cleanupJob, error) {
	pin, err := pinCleanupStage(stage)
	if err != nil {
		return nil, errCleanupIdentity
	}
	defer windows.CloseHandle(pin)
	cmd, err := cleanupCommand(stage)
	if err != nil {
		return nil, err
	}
	exe, err := os.Executable()
	if err != nil || !strings.EqualFold(exe, filepath.Join(filepath.Dir(stage), "YouYu", "YouYu.exe")) {
		return nil, errCleanupIdentity
	}
	helper := filepath.Join(stage, "cleanup.exe")
	lock, err := copyCleanupHelper(exe, helper)
	if err != nil {
		return nil, errors.New("无法准备卸载助手，请检查文件权限和剩余空间后重试")
	}
	created, err := lock.Stat()
	if err != nil {
		lock.Close()
		return nil, errCleanupIdentity
	}
	j, err := startCleanup(cmd)
	if err == nil {
		err = j.expect("ready", 10*time.Second)
	}
	lock.Close()
	if err != nil {
		if j != nil {
			j.abort()
		}
		discardHelper(helper, created)
	}
	return j, err
}

func cleanupOwner(pid uint32, expected string) (windows.Handle, *os.File, error) {
	h, path, err := processHandle(pid)
	if err != nil {
		return 0, nil, err
	}
	var session, ownSession uint32
	var token windows.Token
	if !strings.EqualFold(path, expected) || windows.ProcessIdToSessionId(pid, &session) != nil ||
		windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &ownSession) != nil || session != ownSession ||
		windows.OpenProcessToken(h, windows.TOKEN_QUERY, &token) != nil {
		windows.CloseHandle(h)
		return 0, nil, errCleanupIdentity
	}
	defer token.Close()
	owner, e := token.GetTokenUser()
	self, ee := windows.GetCurrentProcessToken().GetTokenUser()
	if e != nil || ee != nil || !self.User.Sid.Equals(owner.User.Sid) {
		windows.CloseHandle(h)
		return 0, nil, errCleanupIdentity
	}
	file, err := openCleanupFile(path, windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_DELETE)
	if err != nil {
		windows.CloseHandle(h)
		return 0, nil, err
	}
	return h, file, nil
}

func checkStagedImage(file *os.File, path string, access uint32) (*os.File, error) {
	f, err := openCleanupFile(path, windows.FILE_READ_ATTRIBUTES|access, windows.FILE_SHARE_READ|windows.FILE_SHARE_DELETE)
	if err != nil {
		return nil, err
	}
	a, e := file.Stat()
	b, ee := f.Stat()
	if e != nil || ee != nil || !os.SameFile(a, b) {
		f.Close()
		return nil, errCleanupIdentity
	}
	return f, nil
}

func deleteStagedImage(original *os.File, path string) error {
	for until := time.Now().Add(4 * time.Second); ; {
		f, err := checkStagedImage(original, path, windows.DELETE)
		if err == nil {
			remove := byte(1)
			err = windows.SetFileInformationByHandle(windows.Handle(f.Fd()), windows.FileDispositionInfo, &remove, 1)
			f.Close()
		}
		if err == nil || !isTransientLock(err) || time.Now().After(until) {
			return err
		}
		time.Sleep(150 * time.Millisecond)
	}
}

// FinishUninstall accepts no caller-supplied target. Pin the running owner's
// file ID before the rename and remove only that same ID through its handle.
func FinishUninstall() error {
	self, err := os.Executable()
	stage := filepath.Dir(self)
	if err != nil || filepath.Base(self) != "cleanup.exe" || !validCleanupStage(stage) || filepath.Base(stage) != os.Getenv("YOUYU_STAGE") {
		return errCleanupIdentity
	}
	pid, err := strconv.ParseUint(os.Getenv("YOUYU_OWNER"), 10, 32)
	if err != nil {
		return errCleanupIdentity
	}
	owner, original, err := cleanupOwner(uint32(pid), filepath.Join(filepath.Dir(stage), "YouYu", "YouYu.exe"))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(owner)
	defer original.Close()
	image := filepath.Join(stage, "YouYu.exe")
	input := bufio.NewScanner(io.LimitReader(os.Stdin, 64))
	exchange := func(signal, request string) bool {
		_, err := io.WriteString(os.Stdout, signal+"\n")
		return err == nil && input.Scan() && input.Text() == request
	}
	if !exchange("ready", "check") {
		return errCleanupIdentity
	}
	f, err := checkStagedImage(original, image, 0)
	if err != nil {
		return err
	}
	f.Close()
	if !exchange("verified", "apply") {
		return errCleanupIdentity
	}
	if _, err = io.WriteString(os.Stdout, "accepted\n"); err != nil {
		return err
	}
	if status, e := windows.WaitForSingleObject(owner, 15000); e != nil || status != windows.WAIT_OBJECT_0 {
		return errors.New("卸载程序尚未退出")
	}
	return deleteStagedImage(original, image)
}
