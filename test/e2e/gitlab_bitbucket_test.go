//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// doJSON sends req and decodes the answer into out, which may be nil. An answer of
// 300 or over is an error carrying the body, because a forge says what is wrong there.
func doJSON(req *http.Request, out any) error {
	req.Header.Set("Accept", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		detail, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("%s %s: %s: %s", req.Method, req.URL.Path, resp.Status, strings.TrimSpace(string(detail)))
	}
	if out == nil {
		_, err = io.Copy(io.Discard, resp.Body)
		return err
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func jsonRequest(ctx context.Context, method, target string, body any) (*http.Request, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
}

// newestFirst orders by numeric identifier, which is how the tests read prs[0].
func newestFirst(prs []pullRequest) {
	sort.Slice(prs, func(i, j int) bool {
		a, _ := strconv.Atoi(prs[i].Number)
		b, _ := strconv.Atoi(prs[j].Number)
		return a > b
	})
}

// gitlabForge talks to gitlab.com with its own client. Merge requests are the pull
// requests, and `iid` is their number within the project.
// https://docs.gitlab.com/api/merge_requests/
type gitlabForge struct {
	slug  string // group/project
	token string
}

func newGitLabForge(slug, token string) *gitlabForge { return &gitlabForge{slug: slug, token: token} }

func (g *gitlabForge) Name() string      { return "gitlab" }
func (g *gitlabForge) RemoteURL() string { return "https://gitlab.com/" + g.slug + ".git" }

// CloneURL: GitLab takes any non-blank user name with a personal access token.
func (g *gitlabForge) CloneURL() string {
	return "https://oauth2:" + url.QueryEscape(g.token) + "@gitlab.com/" + g.slug + ".git"
}
func (g *gitlabForge) Netrc() []string {
	return []string{"machine gitlab.com login oauth2 password " + g.token}
}
func (g *gitlabForge) Secrets() []string      { return []string{g.token} }
func (g *gitlabForge) GitConfig() [][2]string { return nil }
func (g *gitlabForge) TokenEnv() []string     { return []string{"GITLAB_TOKEN=" + g.token} }
func (g *gitlabForge) SSHURL() string         { return "git@gitlab.com:" + g.slug + ".git" }

func (g *gitlabForge) project() string {
	return "https://gitlab.com/api/v4/projects/" + url.PathEscape(g.slug)
}

func (g *gitlabForge) do(ctx context.Context, method, target string, body, out any) error {
	req, err := jsonRequest(ctx, method, target, body)
	if err != nil {
		return err
	}
	req.Header.Set("PRIVATE-TOKEN", g.token)
	return doJSON(req, out)
}

func (g *gitlabForge) PullRequestsForHead(ctx context.Context, head string) ([]pullRequest, error) {
	var listed []struct {
		IID    int    `json:"iid"`
		State  string `json:"state"`
		Target string `json:"target_branch"`
	}
	// state=all, or one an earlier step closed would be invisible.
	q := url.Values{"source_branch": {head}, "state": {"all"}, "per_page": {"20"}}
	if err := g.do(ctx, http.MethodGet, g.project()+"/merge_requests?"+q.Encode(), nil, &listed); err != nil {
		return nil, err
	}
	prs := []pullRequest{}
	for _, mr := range listed {
		state := "closed"
		if mr.State == "opened" {
			state = "open"
		}
		prs = append(prs, pullRequest{Number: strconv.Itoa(mr.IID), State: state,
			Merged: mr.State == "merged", Base: mr.Target})
	}
	newestFirst(prs)
	return prs, nil
}

func (g *gitlabForge) AddComment(ctx context.Context, number, body string) (string, error) {
	var created struct {
		ID int64 `json:"id"`
	}
	err := g.do(ctx, http.MethodPost, g.project()+"/merge_requests/"+number+"/notes",
		map[string]string{"body": body}, &created)
	return strconv.FormatInt(created.ID, 10), err
}

func (g *gitlabForge) CommentIDs(ctx context.Context, number string) ([]string, error) {
	var listed []struct {
		ID int64 `json:"id"`
	}
	if err := g.do(ctx, http.MethodGet, g.project()+"/merge_requests/"+number+"/notes?per_page=100", nil, &listed); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(listed))
	for _, n := range listed {
		ids = append(ids, strconv.FormatInt(n.ID, 10))
	}
	return ids, nil
}

func (g *gitlabForge) Close(ctx context.Context, number string) error {
	return g.do(ctx, http.MethodPut, g.project()+"/merge_requests/"+number,
		map[string]string{"state_event": "close"}, nil)
}

func (g *gitlabForge) DeleteBranch(ctx context.Context, branch string) error {
	return g.do(ctx, http.MethodDelete,
		g.project()+"/repository/branches/"+url.PathEscape(branch), nil, nil)
}

// bitbucketForge talks to Bitbucket Cloud with its own client.
// https://developer.atlassian.com/cloud/bitbucket/rest/api-group-pullrequests/
type bitbucketForge struct {
	slug    string // workspace/repo
	user    string
	token   string
	sshHost string
}

// newBitbucketForge authenticates as BITBUCKET_USERNAME, defaulting to x-token-auth,
// the user name Bitbucket documents for a repository or workspace access token over
// basic authentication. An Atlassian API token needs the account's e-mail instead.
func newBitbucketForge(slug, token string) *bitbucketForge {
	user := env("BITBUCKET_USERNAME")
	if user == "" {
		user = "x-token-auth"
	}
	return &bitbucketForge{slug: slug, user: user, token: token, sshHost: "ssh.bitbucket.org"}
}

func (b *bitbucketForge) Name() string      { return "bitbucket" }
func (b *bitbucketForge) RemoteURL() string { return "https://bitbucket.org/" + b.slug + ".git" }
func (b *bitbucketForge) CloneURL() string {
	return "https://" + url.UserPassword(b.user, b.token).String() + "@bitbucket.org/" + b.slug + ".git"
}
func (b *bitbucketForge) Netrc() []string {
	return []string{"machine bitbucket.org login " + b.user + " password " + b.token}
}
func (b *bitbucketForge) Secrets() []string { return []string{b.token} }

// GitConfig names the provider because ssh.bitbucket.org, unlike bitbucket.org, is not
// a host maiao recognises.
func (b *bitbucketForge) GitConfig() [][2]string {
	return [][2]string{{"maiao.provider", "bitbucket"}}
}
func (b *bitbucketForge) TokenEnv() []string {
	return []string{"BITBUCKET_TOKEN=" + b.token, "BITBUCKET_USERNAME=" + b.user}
}

// SSHURL uses ssh.bitbucket.org: Bitbucket stopped accepting SSH on bitbucket.org, so
// the SSH host differs from the web host, which the remote is what maiao derives the
// forge from.
func (b *bitbucketForge) SSHURL() string { return "git@" + b.sshHost + ":" + b.slug + ".git" }

func (b *bitbucketForge) repo() string {
	return "https://api.bitbucket.org/2.0/repositories/" + b.slug
}

func (b *bitbucketForge) do(ctx context.Context, method, target string, body, out any) error {
	req, err := jsonRequest(ctx, method, target, body)
	if err != nil {
		return err
	}
	req.SetBasicAuth(b.user, b.token)
	return doJSON(req, out)
}

func (b *bitbucketForge) PullRequestsForHead(ctx context.Context, head string) ([]pullRequest, error) {
	var listed struct {
		Values []struct {
			ID          int    `json:"id"`
			State       string `json:"state"`
			Destination struct {
				Branch struct {
					Name string `json:"name"`
				} `json:"branch"`
			} `json:"destination"`
		} `json:"values"`
	}
	q := url.Values{"q": {fmt.Sprintf(`source.branch.name = %q`, head)}}
	// Every state, repeated: only the open ones come back by default.
	for _, state := range []string{"OPEN", "MERGED", "DECLINED", "SUPERSEDED"} {
		q.Add("state", state)
	}
	if err := b.do(ctx, http.MethodGet, b.repo()+"/pullrequests?"+q.Encode(), nil, &listed); err != nil {
		return nil, err
	}
	prs := []pullRequest{}
	for _, pr := range listed.Values {
		state := "closed"
		if pr.State == "OPEN" {
			state = "open"
		}
		prs = append(prs, pullRequest{Number: strconv.Itoa(pr.ID), State: state,
			Merged: pr.State == "MERGED", Base: pr.Destination.Branch.Name})
	}
	newestFirst(prs)
	return prs, nil
}

func (b *bitbucketForge) AddComment(ctx context.Context, number, body string) (string, error) {
	var created struct {
		ID int64 `json:"id"`
	}
	err := b.do(ctx, http.MethodPost, b.repo()+"/pullrequests/"+number+"/comments",
		map[string]any{"content": map[string]string{"raw": body}}, &created)
	return strconv.FormatInt(created.ID, 10), err
}

func (b *bitbucketForge) CommentIDs(ctx context.Context, number string) ([]string, error) {
	var listed struct {
		Values []struct {
			ID int64 `json:"id"`
		} `json:"values"`
	}
	if err := b.do(ctx, http.MethodGet, b.repo()+"/pullrequests/"+number+"/comments?pagelen=100", nil, &listed); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(listed.Values))
	for _, c := range listed.Values {
		ids = append(ids, strconv.FormatInt(c.ID, 10))
	}
	return ids, nil
}

// Close declines the pull request, which is Bitbucket's closed-without-merging.
func (b *bitbucketForge) Close(ctx context.Context, number string) error {
	return b.do(ctx, http.MethodPost, b.repo()+"/pullrequests/"+number+"/decline", nil, nil)
}

func (b *bitbucketForge) DeleteBranch(ctx context.Context, branch string) error {
	return b.do(ctx, http.MethodDelete, b.repo()+"/refs/branches/"+url.PathEscape(branch), nil, nil)
}
