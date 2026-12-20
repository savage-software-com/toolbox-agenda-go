package agenda

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultBaseURL is where the booking API of Agenda lives.
const DefaultBaseURL = "https://agenda.savage-software.com/api/v1/booking"

// Version is the version of this client, sent in its User-Agent.
const Version = "0.1.0"

// CodeHeader carries the code of the customer's own appointment.
const CodeHeader = "Agenda-Booking"

// The beginnings of a team's keys.
const (
	secretPrefix = "agenda_sk_"
	publicPrefix = "agenda_pk_"
)

// Client talks to the booking API with a key of a team. It is safe for use
// by several goroutines.
type Client struct {
	key      string
	baseURL  string
	http     *http.Client
	language string
	agent    string
}

// Option changes a Client made by New.
type Option func(*Client)

// WithBaseURL has the client talk to another Agenda, such as a local one:
// http://localhost:7800/api/v1/booking.
func WithBaseURL(address string) Option {
	return func(c *Client) { c.baseURL = strings.TrimRight(address, "/") }
}

// WithHTTPClient has the client send its requests with h.
func WithHTTPClient(h *http.Client) Option {
	return func(c *Client) { c.http = h }
}

// WithDefaultLanguage is the language of names and messages when a request
// does not ask for one (WithLanguage), such as da. The names of services
// come in it when the team has it (chosen at Account), otherwise in the
// team's main language; Agenda's own messages in nl, en or it, otherwise in
// the team's language.
func WithDefaultLanguage(lang string) Option {
	return func(c *Client) { c.language = lang }
}

// WithUserAgent puts the site's or app's name before the client's in the
// User-Agent header.
func WithUserAgent(agent string) Option {
	return func(c *Client) { c.agent = agent + " " + c.agent }
}

// New is a client with key, a key of the team: agenda_sk_… on a server,
// agenda_pk_… only from the team's own sites, in a browser.
func New(key string, options ...Option) (*Client, error) {
	key = strings.TrimSpace(key)
	if !strings.HasPrefix(key, secretPrefix) && !strings.HasPrefix(key, publicPrefix) {
		return nil, errors.New("agenda: a key of a team begins with agenda_sk_ or agenda_pk_")
	}

	c := &Client{
		key: key, baseURL: DefaultBaseURL, http: &http.Client{Timeout: 30 * time.Second},
		agent: "toolbox-agenda-go/" + Version,
	}

	for _, o := range options {
		o(c)
	}

	return c, nil
}

// Secret reports whether the client has a secret key of the team.
func (c *Client) Secret() bool { return strings.HasPrefix(c.key, secretPrefix) }

type languageKey struct{}

// WithLanguage asks for names and messages in lang, such as da, for the
// requests made with ctx (see WithDefaultLanguage).
func WithLanguage(ctx context.Context, lang string) context.Context {
	return context.WithValue(ctx, languageKey{}, lang)
}

// currentPath is the customer's own appointment, by the code in CodeHeader.
const currentPath = "/appointments/current"

// call is one request: its method, path, query, body and the code of the
// customer's appointment.
type call struct {
	method string
	path   string
	query  url.Values
	body   any
	code   string
}

// do sends a request and decodes the JSON answer into out.
func (c *Client) do(ctx context.Context, req call, out any) error {
	if req.path == currentPath && strings.TrimSpace(req.code) == "" {
		return ErrNoCode
	}

	address := c.baseURL + req.path
	if len(req.query) > 0 {
		address += "?" + req.query.Encode()
	}

	var body io.Reader

	if req.body != nil {
		payload, err := json.Marshal(req.body)
		if err != nil {
			return fmt.Errorf("agenda: %w", err)
		}

		body = bytes.NewReader(payload)
	}

	r, err := http.NewRequestWithContext(ctx, req.method, address, body)
	if err != nil {
		return fmt.Errorf("agenda: %w", err)
	}

	c.headers(ctx, r, req)

	resp, err := c.http.Do(r)
	if err != nil {
		return fmt.Errorf("agenda: %s %s: %w", req.method, req.path, err)
	}

	defer func() { _ = resp.Body.Close() }()

	payload, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return fmt.Errorf("agenda: %s %s: %w", req.method, req.path, err)
	}

	if resp.StatusCode >= http.StatusBadRequest {
		return apiError(resp, payload)
	}

	if err := json.Unmarshal(payload, out); err != nil {
		return fmt.Errorf("agenda: %s %s: the answer is no JSON of the API: %w", req.method, req.path, err)
	}

	return nil
}

func (c *Client) headers(ctx context.Context, r *http.Request, req call) {
	r.Header.Set("Authorization", "Bearer "+c.key)
	r.Header.Set("Accept", "application/json")
	r.Header.Set("User-Agent", c.agent)

	if req.body != nil {
		r.Header.Set("Content-Type", "application/json")
	}

	lang, _ := ctx.Value(languageKey{}).(string)
	if lang == "" {
		lang = c.language
	}

	if lang != "" {
		r.Header.Set("Accept-Language", lang)
	}

	if req.code != "" {
		r.Header.Set(CodeHeader, req.code)
	}
}

// apiError is the Error of an answer with a status of 400 or more.
func apiError(resp *http.Response, payload []byte) error {
	e := &Error{Status: resp.StatusCode}

	if kind, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); kind != "application/json" ||
		json.Unmarshal(payload, e) != nil || e.Code == "" {
		e.Code, e.Message, e.Fields, e.Next = "", strings.TrimSpace(string(payload)), nil, nil
		if e.Message == "" {
			e.Message = resp.Status
		}
	}

	if seconds, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil {
		e.RetryAfter = time.Duration(seconds) * time.Second
	}

	return e
}
