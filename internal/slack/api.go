package slack

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/marein/dev-cockpit/internal/chatbot"
	"github.com/marein/dev-cockpit/internal/netguard"
)

// DefaultAPI is where Slack's Web API answers.
const DefaultAPI = "https://slack.com/api"

const maxAnswerBytes = 1 << 20

// apiError is a refusal in Slack's own words, an error code like
// invalid_auth. The code is the one part of an answer that is safe to show:
// Slack never puts a token into it.
type apiError struct{ code string }

func (e *apiError) Error() string { return "Slack answered " + e.code + "." }

// limited is Slack asking the cockpit to wait before the next call.
type limited struct{ wait time.Duration }

func (e *limited) Error() string { return "Slack asks to wait before the next call." }

// limitedBy is the refusal of an answer that asks to wait, with the wait it names.
func limitedBy(resp *http.Response) error {
	wait, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
	return &limited{wait: chatbot.WaitOf(wait)}
}

var errUnreachable = errors.New("Slack cannot be reached.")

// client speaks Slack's Web API. A token goes in the Authorization header
// alone, never into an address, and no answer is followed through a
// redirect, so a token never reaches anybody but the API root and the host
// Slack keeps its files on.
type client struct {
	root  string
	http  *http.Client
	files *http.Client
}

func newClient(root string) *client {
	keep := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout: 10 * time.Second,
			Control: netguard.RefuseLinkLocal,
		}).DialContext,
	}
	return &client{
		root:  strings.TrimRight(root, "/"),
		http:  &http.Client{Timeout: 20 * time.Second, CheckRedirect: keep, Transport: transport},
		files: &http.Client{Timeout: 10 * time.Minute, CheckRedirect: keep, Transport: transport},
	}
}

// fileHost says an address of a file is on the host Slack keeps its files
// on: files. before the API's host, the API's own host for a fake of Slack.
func (c *client) fileHost(address string) bool {
	u, err := url.Parse(address)
	root, rootErr := url.Parse(c.root)
	return err == nil && rootErr == nil && u.User == nil && u.Scheme == root.Scheme &&
		(u.Host == root.Host || u.Host == "files."+root.Host)
}

var errFileHost = &apiError{code: "a file address the cockpit does not open"}

// download opens a file Slack keeps, with the bot token.
func (c *client) download(ctx context.Context, address, token string) (io.ReadCloser, error) {
	if !c.fileHost(address) {
		return nil, errFileHost
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, errUnreachable
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.files.Do(req)
	if err != nil {
		return nil, errUnreachable
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, &apiError{code: "status " + strconv.Itoa(resp.StatusCode)}
	}
	return resp.Body, nil
}

// upload sends a file's bytes to the address Slack handed out for it, which
// takes no token.
func (c *client) upload(ctx context.Context, address string, body io.Reader, size int64) error {
	if !c.fileHost(address) {
		return errFileHost
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, body)
	if err != nil {
		return errUnreachable
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := c.files.Do(req)
	if err != nil {
		return errUnreachable
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxAnswerBytes))
	if resp.StatusCode == http.StatusTooManyRequests {
		return limitedBy(resp)
	}
	if resp.StatusCode != http.StatusOK {
		return &apiError{code: "status " + strconv.Itoa(resp.StatusCode)}
	}
	return nil
}

// call posts one method with its fields and reads the answer into out. Every
// failure is worded without the request, so neither the token nor the address
// of the call reaches a log line or the page.
func (c *client) call(ctx context.Context, method, token string, fields url.Values, out any) error {
	_, err := c.scoped(ctx, method, token, fields, out)
	return err
}

// scoped is call that also answers the scopes the token holds, as Slack
// names them in the X-OAuth-Scopes header of an answer, nil where it names
// none.
func (c *client) scoped(ctx context.Context, method, token string, fields url.Values, out any) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.root+"/"+method, strings.NewReader(fields.Encode()))
	if err != nil {
		return nil, errUnreachable
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, errUnreachable
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, limitedBy(resp)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &apiError{code: "status " + strconv.Itoa(resp.StatusCode)}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswerBytes))
	if err != nil {
		return nil, errUnreachable
	}
	var head struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &head); err != nil {
		return nil, &apiError{code: "something that is no JSON"}
	}
	if !head.OK {
		code := errorCode(head.Error)
		if code == "ratelimited" || code == "rate_limited" {
			return nil, limitedBy(resp)
		}
		return nil, &apiError{code: code}
	}
	if out != nil {
		if err := json.Unmarshal(body, out); err != nil {
			return nil, &apiError{code: "something that is no JSON"}
		}
	}
	var held []string
	for _, scope := range strings.Split(resp.Header.Get("X-OAuth-Scopes"), ",") {
		if scope = strings.TrimSpace(scope); scope != "" {
			held = append(held, scope)
		}
	}
	return held, nil
}

// errorCode keeps an error code to what Slack's codes are made of, so an
// answer cannot put words of its own onto the page.
func errorCode(code string) string {
	var b strings.Builder
	for _, r := range code {
		if b.Len() == 40 {
			break
		}
		if r == '_' || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "an error without a name"
	}
	return b.String()
}

// codeOf is the error code of a refusal, empty for every other failure.
func codeOf(err error) string {
	var refusal *apiError
	if errors.As(err, &refusal) {
		return refusal.code
	}
	return ""
}

// refusedToken says the token itself was refused, which no retry mends.
func refusedToken(err error) bool {
	switch codeOf(err) {
	case "invalid_auth", "not_authed", "account_inactive", "token_revoked", "token_expired",
		"not_allowed_token_type", "no_permission", "team_access_not_granted", "ekm_access_denied", "org_login_required":
		return true
	}
	return false
}
