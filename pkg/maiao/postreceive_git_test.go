//go:build unix

package maiao

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/runetes/maiao/pkg/testutil"
	"github.com/runetes/maiao/pkg/testutil/sshtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// serveReceivePack runs real git receive-pack behind a session and, as a forge
// does, kills it with its hooks when the client closes the session.
func serveReceivePack(t *testing.T, s *sshtest.Session, repository string) {
	cmd := exec.Command("git", "receive-pack", repository)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if !assert.NoError(t, err) {
		return
	}
	cmd.Stdout = s
	cmd.Stderr = s.Stderr()
	if !assert.NoError(t, cmd.Start()) {
		return
	}
	go func() {
		_, _ = io.Copy(stdin, s)
		_ = stdin.Close()
	}()
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	select {
	case <-s.Closed:
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-exited
	case <-exited:
		s.Exit(uint32(cmd.ProcessState.ExitCode()))
	}
}

func TestPushLetsGitRunPostReceive(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	marker := filepath.Join(t.TempDir(), "post-receive-ran")
	bare := filepath.Join(t.TempDir(), "repo.git")
	outcome := make(chan string, 1)
	server := sshtest.New(t, func(s *sshtest.Session) {
		assert.True(t, strings.HasPrefix(s.Command, "git-receive-pack "), s.Command)
		serveReceivePack(t, s, bare)
		if _, err := os.Stat(marker); err != nil {
			outcome <- hookAbandoned
			return
		}
		outcome <- hookCompleted
	})
	server.IsolateHome(t)
	testutil.Cmd(t, "git", "init", "-q", "--bare", bare)
	testutil.Cmd(t, "git", "-C", bare, "config", "receive.autogc", "false")
	hook := fmt.Sprintf("#!/bin/sh\nsleep %d\ntouch '%s'\n", int(hookRuntime.Seconds()), marker)
	require.NoError(t, os.WriteFile(filepath.Join(bare, "hooks", "post-receive"), []byte(hook), 0700))

	_, err := sendOneChange(t, server.URL("owner/repo.git"))

	require.NoError(t, err)
	assert.Equal(t, hookCompleted, hookOutcome(t, outcome))
	assert.NotEmpty(t, testutil.CmdOutput(t, "git", "-C", bare, "rev-parse", "refs/heads/maiao.I111"))
}
