package maiao

// Over HTTP, a server may tie the process serving a push to the request, which
// ends when the client goes away. maiao is gone as soon as it has created the
// pull requests, so these tests send the review from a process of its own, which
// exits as soon as the review is sent.

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing/format/pktline"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/capability"
	"github.com/runetes/maiao/pkg/testutil/sshtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	pushToVariable     = "MAIAO_TEST_PUSH_TO"
	hookCutByHangingUp = "post-receive abandoned: the client closed the connection before the server ended the response"
)

// TestHelperProcessSendsAReviewAndExits is not a test: it is the maiao process
// the tests below start.
func TestHelperProcessSendsAReviewAndExits(t *testing.T) {
	remoteURL := os.Getenv(pushToVariable)
	if remoteURL == "" {
		t.Skip("only runs as the process another test starts")
	}
	_, err := sendOneChange(t, remoteURL)
	require.NoError(t, err)
	// As maiao does once it is done: nothing gets to tidy the connections up.
	os.Exit(0)
}

// sendOneChangeAndExit sends a review to remoteURL from a process of its own. It
// gets none of the environment of the developer, whose credentials are not the
// test server's to see.
func sendOneChangeAndExit(t *testing.T, remoteURL string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestHelperProcessSendsAReviewAndExits$")
	cmd.Env = []string{
		pushToVariable + "=" + remoteURL,
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + t.TempDir(),
		// What the process leaves behind by exiting is removed with this.
		"TMPDIR=" + t.TempDir(),
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_TERMINAL_PROMPT=0",
		"GITEA_TOKEN=test-token",
	}
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
}

// advertiseOverHTTP answers the request which opens a push.
func advertiseOverHTTP(w http.ResponseWriter) error {
	w.Header().Set("Content-Type", "application/x-git-receive-pack-advertisement")
	encoder := pktline.NewEncoder(w)
	if err := encoder.EncodeString("# service=git-receive-pack\n"); err != nil {
		return err
	}
	if err := encoder.Flush(); err != nil {
		return err
	}
	refs := packp.NewAdvRefs()
	if err := refs.Capabilities.Set(capability.ReportStatus); err != nil {
		return err
	}
	return refs.Encode(w)
}

func TestAnHTTPPushLetsTheServerFinishAfterReportingSuccess(t *testing.T) {
	outcome := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			assert.NoError(t, advertiseOverHTTP(w))
			return
		}
		req := packp.NewReferenceUpdateRequest()
		if !assert.NoError(t, req.Decode(r.Body)) {
			return
		}
		// The server only notices a client leaving once it has read all it sent.
		if _, err := io.Copy(io.Discard, req.Packfile); !assert.NoError(t, err) {
			return
		}
		w.Header().Set("Content-Type", "application/x-git-receive-pack-result")
		if !assert.NoError(t, sshtest.Report(w, req, nil)) {
			return
		}
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
			outcome <- hookCutByHangingUp
		case <-time.After(hookRuntime):
			outcome <- hookCompleted
		}
	}))
	t.Cleanup(server.Close)

	sendOneChangeAndExit(t, server.URL+"/owner/repo.git")

	assert.Equal(t, hookCompleted, hookOutcome(t, outcome))
}
