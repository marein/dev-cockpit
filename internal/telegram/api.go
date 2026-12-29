package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/marein/dev-cockpit/internal/chatbot"
	"github.com/marein/dev-cockpit/internal/netguard"
)

// DefaultAPI is where Telegram's Bot API answers.
const DefaultAPI = "https://api.telegram.org"

const (
	maxAnswerBytes = 8 << 20
	callWait       = 20 * time.Second
	// transferWait bounds a file going up or coming down, which takes
	// longer than a call.
	transferWait = 5 * time.Minute
)

// apiError is a refusal in Telegram's words: its error code, its
// description cleaned to one bounded line without the token, and how long it
// asks to wait before the next call.
type apiError struct {
	code  int
	words string
	wait  time.Duration
}

func (e *apiError) Error() string { return "Telegram answered: " + e.words }

// unreachable is a call that got no answer. Why is the cause without the
// address of the call and without the token, for the log alone.
type unreachable struct{ why string }

func (e *unreachable) Error() string { return "Telegram cannot be reached." }

// client speaks Telegram's Bot API. The token stands in the address of every
// call, /bot<token>/<method>, so exchange is the one place a request is made,
// and no error leaves it that holds the address or the token. No answer is
// followed through a redirect.
type client struct {
	root  string
	token string
	http  *http.Client
}

func newClient(root, token string) *client {
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout: 10 * time.Second,
			Control: netguard.RefuseLinkLocal,
		}).DialContext,
		TLSHandshakeTimeout: 10 * time.Second,
	}
	return &client{
		root:  strings.TrimRight(root, "/"),
		token: token,
		http:  &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: transport},
	}
}

// call posts one method with its parameters as JSON and reads the result
// into out, within callWait.
func (c *client) call(ctx context.Context, method string, params, out any) error {
	ctx, cancel := context.WithTimeout(ctx, callWait)
	defer cancel()
	return c.do(ctx, method, params, out)
}

// botPath is the part of an address that names a bot and its token, matched
// beside the token itself so a token of another bot is cut out too.
var botPath = regexp.MustCompile(`bot[0-9]+:[A-Za-z0-9_-]+`)

// scrub is text without the token and without anything shaped like one.
func (c *client) scrub(s string) string {
	if c.token != "" {
		s = strings.ReplaceAll(s, c.token, "…")
	}
	return botPath.ReplaceAllString(s, "bot…")
}

func (c *client) do(ctx context.Context, method string, params, out any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return &apiError{words: "parameters that are no JSON"}
	}
	resp, err := c.exchange(ctx, http.MethodPost, "bot", method, bytes.NewReader(body), "application/json")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return c.result(resp, out)
}

// upload posts a method as a form that carries files, written by form while
// it goes, within transferWait.
func (c *client) upload(ctx context.Context, method string, form func(*multipart.Writer) error, out any) error {
	ctx, cancel := context.WithTimeout(ctx, transferWait)
	defer cancel()
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		err := form(mw)
		if err == nil {
			err = mw.Close()
		}
		pw.CloseWithError(err)
	}()
	defer pr.Close()
	resp, err := c.exchange(ctx, http.MethodPost, "bot", method, pr, mw.FormDataContentType())
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return c.result(resp, out)
}

// filePath is a file's path as getFile names it, which travels into an
// address: plain segments, none of them a step up.
var filePath = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]*(/[A-Za-z0-9_-][A-Za-z0-9_.-]*)*$`)

// fetch downloads a file Telegram keeps for the bot, by the path getFile
// named, at most limit bytes, within transferWait.
func (c *client) fetch(ctx context.Context, path string, limit int64) ([]byte, error) {
	if len(path) > 256 || !filePath.MatchString(path) || strings.Contains(path, "..") {
		return nil, &apiError{words: "a file path that is not one"}
	}
	ctx, cancel := context.WithTimeout(ctx, transferWait)
	defer cancel()
	resp, err := c.exchange(ctx, http.MethodGet, "file/bot", path, nil, "")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &apiError{code: resp.StatusCode, words: "status " + strconv.Itoa(resp.StatusCode)}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	switch {
	case err != nil:
		return nil, &unreachable{why: "the download broke off"}
	case int64(len(data)) > limit:
		return nil, errTooLarge
	}
	return data, nil
}

// exchange makes one request under the bot's address, prefix "bot" for a
// method and "file/bot" for a file. Every call of the bot goes through it,
// and a failure leaves it worded without the address and the token.
func (c *client) exchange(ctx context.Context, verb, prefix, path string, body io.Reader, kind string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, verb, c.root+"/"+prefix+c.token+"/"+path, body)
	if err != nil {
		return nil, &unreachable{why: "the request could not be made"}
	}
	if kind != "" {
		req.Header.Set("Content-Type", kind)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		var cause *url.Error
		why := "no answer"
		switch {
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			why = "no answer in time"
		case errors.As(err, &cause):
			why = c.scrub(cause.Err.Error())
		}
		return nil, &unreachable{why: chatbot.OneLine(why, 200)}
	}
	return resp, nil
}

// result reads an answer of the Bot API into out, or the refusal it holds.
func (c *client) result(resp *http.Response, out any) error {
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswerBytes))
	if err != nil {
		return &unreachable{why: "the answer broke off"}
	}
	var answer struct {
		OK          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		Code        int             `json:"error_code"`
		Description string          `json:"description"`
		Parameters  struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
	}
	if json.Unmarshal(data, &answer) != nil {
		refusal := &apiError{code: resp.StatusCode, words: "status " + strconv.Itoa(resp.StatusCode) + " without JSON"}
		if refusal.code == http.StatusTooManyRequests {
			wait, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
			refusal.wait = chatbot.WaitOf(wait)
		}
		return refusal
	}
	if !answer.OK {
		code := answer.Code
		if code == 0 || resp.StatusCode == http.StatusTooManyRequests {
			code = resp.StatusCode
		}
		words := chatbot.OneLine(c.scrub(answer.Description), 200)
		if words == "" {
			words = "error " + strconv.Itoa(code)
		}
		refusal := &apiError{code: code, words: words}
		if code == http.StatusTooManyRequests {
			refusal.wait = chatbot.WaitOf(answer.Parameters.RetryAfter)
		}
		return refusal
	}
	if out != nil && json.Unmarshal(answer.Result, out) != nil {
		return &apiError{code: resp.StatusCode, words: "a result that is no JSON"}
	}
	return nil
}

// refusal is the refusal err holds, nil for every other failure.
func refusal(err error) *apiError {
	var e *apiError
	if errors.As(err, &e) {
		return e
	}
	return nil
}

// says tells whether Telegram refused a call with words that hold part, in
// any case.
func says(err error, part string) bool {
	e := refusal(err)
	return e != nil && strings.Contains(strings.ToLower(e.words), part)
}

// refusedToken says Telegram refused the token itself, which no retry mends.
func refusedToken(err error) bool {
	e := refusal(err)
	return e != nil && (e.code == http.StatusUnauthorized || (e.code == http.StatusNotFound && strings.EqualFold(e.words, "Not Found")))
}
