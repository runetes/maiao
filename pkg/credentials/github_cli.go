package credentials

import (
	"context"
	"fmt"
	"strings"
	"time"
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

	out, err := run(runOpts{path: "gh", args: []string{"auth", "token", "--hostname", host}, ctx: ctx})
	if ctx.Err() != nil {
		return nil, fmt.Errorf("gh auth token for %s: %w", host, ctx.Err())
	}
	if err != nil {
		return nil, fmt.Errorf("gh auth token for %s: %w", host, err)
	}
	token := strings.TrimSpace(out)
	if token == "" {
		return nil, fmt.Errorf("gh auth token for %s returned no token", host)
	}
	return &Credentials{Username: "x-access-token", Password: token}, nil
}
