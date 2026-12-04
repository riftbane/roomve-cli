// Package mcp is a small client of the Model Context Protocol over streamable HTTP, enough to call the tools of
// Roomve MCP (https://workspace.roomve.it/mcp): the server is stateless, so every call is one POST.
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

// ProtocolVersion is the MCP revision wr speaks.
const ProtocolVersion = "2025-06-18"

// ErrUnauthorized is returned when the server refuses the token (HTTP 401).
var ErrUnauthorized = errors.New("not logged in, or the login has expired: run `wr login`")

// TokenSource gives the bearer token to send; Refresh is called once after a 401.
type TokenSource interface {
	Token(ctx context.Context) (string, error)
	Refresh(ctx context.Context) (bool, error)
}

// Content is one item of a tool result.
type Content struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

// Result is what a tool returns.
type Result struct {
	Content []Content `json:"content"`
	IsError bool      `json:"isError"`
}

// Text joins the text items of a result.
func (r *Result) Text() string {
	var parts []string
	for _, c := range r.Content {
		if c.Type == "text" {
			parts = append(parts, c.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// Tool is one tool as tools/list describes it.
type Tool struct {
	Name        string          `json:"name"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
	Annotations struct {
		ReadOnly    *bool `json:"readOnlyHint"`
		Destructive *bool `json:"destructiveHint"`
	} `json:"annotations"`
}

// Progress is called with the progress notifications of a long call (image generation).
type Progress func(progress, total float64, message string)

// Client calls one MCP endpoint.
type Client struct {
	URL       string
	Tokens    TokenSource
	HTTP      *http.Client
	UserAgent string
	next      atomic.Int64
}

// New makes a client for an endpoint.
func New(url string, tokens TokenSource, userAgent string) *Client {
	return &Client{URL: url, Tokens: tokens, HTTP: &http.Client{Timeout: 15 * time.Minute}, UserAgent: userAgent}
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcMessage struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *rpcError       `json:"error,omitempty"`
}

// CallTool calls a tool with its arguments.
func (c *Client) CallTool(ctx context.Context, name string, args map[string]any, progress Progress) (*Result, error) {
	if args == nil {
		args = map[string]any{}
	}
	params := map[string]any{"name": name, "arguments": args}
	if progress != nil {
		params["_meta"] = map[string]any{"progressToken": fmt.Sprintf("wr-%d", time.Now().UnixNano())}
	}
	raw, err := c.request(ctx, "tools/call", params, progress)
	if err != nil {
		return nil, err
	}
	var r Result
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("unexpected answer from the server: %w", err)
	}
	return &r, nil
}

// ListTools returns the tools of the server.
func (c *Client) ListTools(ctx context.Context) ([]Tool, error) {
	var all []Tool
	cursor := ""
	for {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		raw, err := c.request(ctx, "tools/list", params, nil)
		if err != nil {
			return nil, err
		}
		var page struct {
			Tools      []Tool `json:"tools"`
			NextCursor string `json:"nextCursor"`
		}
		if err := json.Unmarshal(raw, &page); err != nil {
			return nil, fmt.Errorf("unexpected answer from the server: %w", err)
		}
		all = append(all, page.Tools...)
		if page.NextCursor == "" {
			return all, nil
		}
		cursor = page.NextCursor
	}
}

func (c *Client) request(ctx context.Context, method string, params any, progress Progress) (json.RawMessage, error) {
	id := c.next.Add(1)
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	if err != nil {
		return nil, err
	}
	resp, err := c.post(ctx, body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized && c.Tokens != nil {
		resp.Body.Close()
		ok, rerr := c.Tokens.Refresh(ctx)
		if rerr != nil {
			return nil, rerr
		}
		if !ok {
			return nil, ErrUnauthorized
		}
		if resp, err = c.post(ctx, body); err != nil {
			return nil, err
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, ErrUnauthorized
	}
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("%s answered HTTP %d: %s", c.URL, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	want := fmt.Sprint(id)
	handle := func(m *rpcMessage) (json.RawMessage, bool, error) {
		if m.Method == "notifications/progress" && progress != nil {
			var p struct {
				Progress float64 `json:"progress"`
				Total    float64 `json:"total"`
				Message  string  `json:"message"`
			}
			if json.Unmarshal(m.Params, &p) == nil {
				progress(p.Progress, p.Total, p.Message)
			}
			return nil, false, nil
		}
		if strings.Trim(string(m.ID), `"`) != want || m.Method != "" {
			return nil, false, nil
		}
		if m.Error != nil {
			return nil, true, fmt.Errorf("%s (error %d)", m.Error.Message, m.Error.Code)
		}
		return m.Result, true, nil
	}
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		return readSSE(resp.Body, handle)
	}
	var m rpcMessage
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		return nil, fmt.Errorf("unexpected answer from the server: %w", err)
	}
	r, done, err := handle(&m)
	if err != nil {
		return nil, err
	}
	if !done {
		return nil, errors.New("the server sent no answer")
	}
	return r, nil
}

func (c *Client) post(ctx context.Context, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", ProtocolVersion)
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	if c.Tokens != nil {
		tok, err := c.Tokens.Token(ctx)
		if err != nil {
			return nil, err
		}
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("cannot reach %s: %w", c.URL, err)
	}
	return resp, nil
}

func readSSE(r io.Reader, handle func(*rpcMessage) (json.RawMessage, bool, error)) (json.RawMessage, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 64<<20)
	var data strings.Builder
	flush := func() (json.RawMessage, bool, error) {
		if data.Len() == 0 {
			return nil, false, nil
		}
		var m rpcMessage
		err := json.Unmarshal([]byte(data.String()), &m)
		data.Reset()
		if err != nil {
			return nil, false, nil
		}
		return handle(&m)
	}
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if res, done, err := flush(); err != nil || done {
				return res, err
			}
		case strings.HasPrefix(line, "data:"):
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	if res, done, err := flush(); err != nil || done {
		return res, err
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("the connection broke: %w", err)
	}
	return nil, errors.New("the server closed the stream without an answer")
}
