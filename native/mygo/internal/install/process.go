package install

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"time"
)

const (
	ApplyArgument  = "--apply-update"
	AcceptArgument = "--finish-install"
	launchTimeout  = 25 * time.Second
)

// Pending is one child process that is waiting for a commit. Closing the
// parent's pipe without sending the commit aborts its part of the handoff.
type Pending struct {
	cmd  *exec.Cmd
	in   *os.File
	done <-chan error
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
	ready := make(chan bool, 1)
	go func() {
		s := bufio.NewScanner(io.LimitReader(read, 512))
		for s.Scan() {
			if s.Text() == expected {
				ready <- true
				return
			}
		}
		ready <- false
	}()
	select {
	case ok := <-ready:
		if ok {
			return child, nil
		}
	case <-done:
		send.Close()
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
	child, err := Start(ctx, exec.Command(entry, AcceptArgument), "ready "+version)
	if err != nil {
		return errors.New("新版未完成启动")
	}
	return child.Commit()
}

func Relaunch(entry string) error {
	cmd := exec.Command(entry)
	if err := cmd.Start(); err != nil {
		return errors.New("请手动启动原版本")
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
