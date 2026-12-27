package install

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

const (
	ApplyArgument  = "--apply-update"
	AcceptArgument = "--finish-install"
	QuitArgument   = "--quit-for-setup"
	launchTimeout  = 25 * time.Second
)

// Pending is one child process that is waiting for a commit. Closing the
// parent's pipe without sending the commit aborts its part of the handoff.
type Pending struct {
	cmd     *exec.Cmd
	in      *os.File
	done    <-chan error
	onAbort func()
}

func Start(ctx context.Context, cmd *exec.Cmd, expected string) (*Pending, error) {
	read, write, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer read.Close()
	defer write.Close()
	receive, send, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer receive.Close()
	cmd.Stdin = receive
	cmd.Stdout = write
	if err = cmd.Start(); err != nil {
		send.Close()
		return nil, err
	}
	receive.Close()
	write.Close()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	child := &Pending{cmd: cmd, in: send, done: done}
	type signal struct {
		ok  bool
		err error
	}
	ready := make(chan signal, 1)
	go func() {
		s := bufio.NewScanner(io.LimitReader(read, 2048))
		for s.Scan() {
			line := s.Text()
			if line == expected {
				ready <- signal{ok: true}
				return
			}
			if msg, ok := strings.CutPrefix(line, "error "); ok && msg != "" {
				ready <- signal{err: errors.New(msg)}
				return
			}
		}
		ready <- signal{}
	}()
	select {
	case res := <-ready:
		if res.ok {
			return child, nil
		}
		if res.err != nil {
			child.Abort()
			return nil, res.err
		}
	case <-done:
		send.Close()
		select {
		case res := <-ready:
			if res.err != nil {
				return nil, res.err
			}
		default:
		}
		return nil, errors.New("新进程已提前退出")
	case <-ctx.Done():
	}
	child.Abort()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, errors.New("新进程未就绪")
}
func (p *Pending) Commit() error {
	_, err := io.WriteString(p.in, "apply\n")
	p.in.Close()
	if err != nil {
		p.Abort()
		return errors.New("无法确认安装")
	}
	return nil
}
func (p *Pending) Abort() {
	p.in.Close()
	select {
	case <-p.done:
	case <-time.After(1500 * time.Millisecond):
		_ = p.cmd.Process.Kill()
		<-p.done
	}
	if p.onAbort != nil {
		p.onAbort()
	}
}

// Confirm is called in the child. Only a live initiating process holding both
// anonymous pipes can authorize the next step.
func Confirm(message string) error {
	if _, err := io.WriteString(os.Stdout, message+"\n"); err != nil {
		return err
	}
	var response [6]byte
	if _, err := io.ReadFull(os.Stdin, response[:]); err != nil || string(response[:]) != "apply\n" {
		return errors.New("安装已取消")
	}
	return nil
}

func Launch(ctx context.Context, entry, version string) error {
	ctx, cancel := context.WithTimeout(ctx, launchTimeout)
	defer cancel()
	cmd := exec.Command(entry, AcceptArgument)
	if runtime.GOOS == "windows" {
		cmd.Dir = parentWorkDirForExe(entry)
	}
	child, err := Start(ctx, cmd, "ready "+version)
	if err != nil {
		return errors.New("新版未完成启动")
	}
	return child.Commit()
}

func Relaunch(entry string) error {
	cmd := exec.Command(entry)
	if runtime.GOOS == "windows" {
		cmd.Dir = parentWorkDirForExe(entry)
	}
	if err := cmd.Start(); err != nil {
		return errors.New("请手动启动原版本")
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
