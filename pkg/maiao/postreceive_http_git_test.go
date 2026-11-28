//go:build unix

package maiao

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/go-git/go-git/v5/plumbing/format/pktline"
	"github.com/runetes/maiao/pkg/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// flushingWriter sends each write to the client as it comes.
type flushingWriter struct{ w http.ResponseWriter }

func (f flushingWriter) Write(p []byte) (int, error) {
	n, err := f.w.Write(p)
	f.w.(http.Flusher).Flush()
	return n, err
}

// advertiseReceivePack answers the request which opens a push to repository.
func advertiseReceivePack(t *testing.T, w http.ResponseWriter, repository string) {
	w.Header().Set("Content-Type", "application/x-git-receive-pack-advertisement")
	encoder := pktline.NewEncoder(w)
	assert.NoError(t, encoder.EncodeString("# service=git-receive-pack\n"))
	assert.NoError(t, encoder.Flush())
	cmd := exec.Command("git", "receive-pack", "--stateless-rpc", "--advertise-refs", repository)
	cmd.Stdout = w
	assert.NoError(t, cmd.Run())
}

// serveReceivePackOverHTTP runs real git receive-pack behind a request, sending
// its output as it comes, and ends it with its hooks when the context of the
// request ends, as Gitea does.
func serveReceivePackOverHTTP(t *testing.T, w http.ResponseWriter, r *http.Request, repository string) {
	cmd := exec.CommandContext(r.Context(), "git", "receive-pack", "--stateless-rpc", repository)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.Stdin = r.Body
	cmd.Stdout = flushingWriter{w}
	cmd.Stderr = os.Stderr
	w.Header().Set("Content-Type", "application/x-git-receive-pack-result")
	if err := cmd.Run(); err != nil {
		t.Logf("git receive-pack: %v", err)
	}
}

func TestAnHTTPPushLetsGitRunPostReceive(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	marker := filepath.Join(t.TempDir(), "post-receive-ran")
	bare := filepath.Join(t.TempDir(), "repo.git")
	testutil.Cmd(t, "git", "init", "-q", "--bare", bare)
	testutil.Cmd(t, "git", "-C", bare, "config", "receive.autogc", "false")
	hook := fmt.Sprintf("#!/bin/sh\nsleep %d\ntouch '%s'\n", int(hookRuntime.Seconds()), marker)
	require.NoError(t, os.WriteFile(filepath.Join(bare, "hooks", "post-receive"), []byte(hook), 0700))
	outcome := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			advertiseReceivePack(t, w, bare)
			return
		}
		serveReceivePackOverHTTP(t, w, r, bare)
		if _, err := os.Stat(marker); err != nil {
			outcome <- hookCutByHangingUp
			return
		}
		outcome <- hookCompleted
	}))
	t.Cleanup(server.Close)

	sendOneChangeAndExit(t, server.URL+"/owner/repo.git")

	assert.Equal(t, hookCompleted, hookOutcome(t, outcome))
	assert.NotEmpty(t, testutil.CmdOutput(t, "git", "-C", bare, "rev-parse", "refs/heads/maiao.I111"))
}
