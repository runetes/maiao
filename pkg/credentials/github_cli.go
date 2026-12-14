package credentials

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/runetes/maiao/pkg/log"
	"github.com/sirupsen/logrus"
)

const githubCLITimeout = 5 * time.Second

// GitHubCLI reads the current token from gh without storing it in maiao.
type GitHubCLI struct {
	timeout time.Duration
}

func (c *GitHubCLI) CredentialForHost(host string) (*Credentials, error) {
	// GitHub.com API requests use api.github.com, but gh stores the login
	// under github.com. Enterprise uses the same host for both.
	if strings.EqualFold(host, "api.github.com") {
		host = "github.com"
	}

	timeout := c.timeout
	if timeout <= 0 {
		timeout = githubCLITimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	logger := log.Logger.WithFields(logrus.Fields{"host": host, "source": "gh"})
	logger.WithField("timeout", timeout).Debug("running gh auth token")

	out, err := run(runOpts{path: "gh", args: []string{"auth", "token", "--hostname", host}, ctx: ctx})
	token := strings.TrimSpace(out)
	if ctx.Err() != nil {
		err = ctx.Err()
	} else if err == nil && token == "" {
		err = errors.New("no token returned")
	}
	if err != nil {
		// The runner does not capture stderr; never log command output here.
		logger.WithError(err).Debug("gh auth token failed; trying next credential source")
		return nil, fmt.Errorf("gh auth token for %s: %w", host, err)
	}
	logger.Debug("using GitHub CLI token")
	return &Credentials{Username: "x-access-token", Password: token}, nil
}
