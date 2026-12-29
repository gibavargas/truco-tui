package netroom

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"truco-tui/internal/truco"
)

// DefaultServerURL is the default HTTPS room server for seamless cross-play
// between TUI, desktop, and browser clients without relays or port forwarding.
const DefaultServerURL = "https://truco.jvguidi.com.br"

// ServerURL returns TRUCO_SERVER_URL if configured, otherwise DefaultServerURL.
func ServerURL() string {
	if raw := strings.TrimSpace(os.Getenv("TRUCO_SERVER_URL")); raw != "" {
		return strings.TrimRight(raw, "/")
	}
	return DefaultServerURL
}

// Event mirrors a normalized appcore event emitted by /api/*.
type Event struct {
	Kind    string         `json:"kind"`
	Payload map[string]any `json:"payload"`
}

// ActionFlags mirrors bundle.ui.actions from the server response.
type ActionFlags struct {
	CanPlayCard     bool `json:"can_play_card"`
	CanPlayFaceDown bool `json:"can_play_face_down"`
	CanAskOrRaise   bool `json:"can_ask_or_raise"`
	CanAccept       bool `json:"can_accept"`
	CanRefuse       bool `json:"can_refuse"`
	CanNewHand      bool `json:"can_new_hand"`
	CanStartMatch   bool `json:"can_start_with_cpu"`
	CanSendSignal   bool `json:"can_send_signal"`
	CanRequestMatch bool `json:"can_request_rematch"`
	LocalPlayerID   int  `json:"local_player_id"`
	LocalTeam       int  `json:"local_team"`
	MustRespond     bool `json:"must_respond"`
}

// Update carries the latest room/match state pushed by SSE or HTTP responses.
type Update struct {
	Mode          string
	Variant       string
	RoomCode      string
	SpectatorCode string
	ShareURL      string
	AssignedSeat  int
	HostSeat      int
	NumPlayers    int
	Slots         []string
	Connected     []bool
	Started       bool
	Match         *truco.Snapshot
	Events        []Event
	Actions       ActionFlags
	Err           error
	Closed        bool
}

// Client connects a TUI or desktop client to a Truco HTTPS room server using
// plain outbound TLS :443 (HTTP JSON + Server-Sent Events /api/stream).
type Client struct {
	baseURL    string
	httpClient *http.Client
	sseClient  *http.Client

	mu          sync.Mutex
	sessionID   string
	resumeToken string
	lastRev     string
	state       Update
	closed      bool
	streamCtx   context.Context
	streamStop  context.CancelFunc
	streamWG    sync.WaitGroup

	updates chan Update
}

// NewClient constructs a room client targeting baseURL (defaults to ServerURL()).
func NewClient(baseURL string) *Client {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = ServerURL()
	}
	return &Client{
		baseURL:    baseURL,
		httpClient: &http.Client{Timeout: 15 * time.Second},
		sseClient:  &http.Client{Timeout: 0},
		updates:    make(chan Update, 32),
		state: Update{
			AssignedSeat: -1,
			HostSeat:     -1,
		},
	}
}

// BaseURL returns the configured server origin.
func (c *Client) BaseURL() string { return c.baseURL }

// Updates returns a buffered channel receiving state/event updates.
func (c *Client) Updates() <-chan Update { return c.updates }

// State returns a snapshot of the most recent Update.
func (c *Client) State() Update {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.state
	out.Slots = append([]string(nil), c.state.Slots...)
	out.Connected = append([]bool(nil), c.state.Connected...)
	out.Events = append([]Event(nil), c.state.Events...)
	return out
}

// CreateSession opens a server session and configures the locale.
func (c *Client) CreateSession(ctx context.Context, locale string) error {
	var resp apiResponse
	if err := c.post(ctx, "createSession", map[string]any{}, &resp); err != nil {
		return err
	}
	if !resp.OK || strings.TrimSpace(resp.SessionID) == "" {
		return fmt.Errorf("createSession failed: %s", resp.errorMessage())
	}
	c.mu.Lock()
	c.sessionID = resp.SessionID
	c.resumeToken = resp.ResumeToken
	c.mu.Unlock()
	if strings.TrimSpace(locale) != "" {
		_ = c.action(ctx, "setLocale", map[string]any{"locale": locale})
	}
	return nil
}

// HostRoom creates a 6-char room hosted on the HTTPS server.
func (c *Client) HostRoom(ctx context.Context, name string, numPlayers int, variant string) (roomCode, shareURL string, u Update, err error) {
	if c.getSessionID() == "" {
		if err = c.CreateSession(ctx, "pt-BR"); err != nil {
			return "", "", Update{}, err
		}
	}
	u, err = c.doAction(ctx, "startOnlineHost", map[string]any{
		"name":       name,
		"numPlayers": numPlayers,
		"variant":    variant,
	})
	if err != nil {
		return "", "", Update{}, err
	}
	return u.RoomCode, u.ShareURL, u, nil
}

// JoinRoom joins an existing 6-char room hosted by a Browser or TUI player.
func (c *Client) JoinRoom(ctx context.Context, code, name, role string) (Update, error) {
	if c.getSessionID() == "" {
		if err := c.CreateSession(ctx, "pt-BR"); err != nil {
			return Update{}, err
		}
	}
	code = strings.TrimSpace(code)
	if u, err := url.Parse(code); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		q := u.Query()
		for _, k := range []string{"convite", "sala", "invite", "room"} {
			if v := strings.TrimSpace(q.Get(k)); v != "" {
				code = v
				break
			}
		}
	}
	if strings.TrimSpace(role) == "" {
		role = "auto"
	}
	return c.doAction(ctx, "joinOnline", map[string]any{
		"code": code,
		"name": name,
		"role": role,
	})
}

// StartMatch starts the hosted room match, optionally filling empty seats with CPUs.
func (c *Client) StartMatch(ctx context.Context, fillWithCPU bool, cpuProfile string) (Update, error) {
	payload := map[string]any{"fillWithCPU": fillWithCPU}
	if strings.TrimSpace(cpuProfile) != "" {
		payload["cpuProfile"] = cpuProfile
	}
	return c.doAction(ctx, "startOnlineMatch", payload)
}

func (c *Client) Play(ctx context.Context, cardIndex int, faceDown bool) (Update, error) {
	return c.doAction(ctx, "play", map[string]any{"cardIndex": cardIndex, "faceDown": faceDown})
}

func (c *Client) Truco(ctx context.Context) (Update, error) {
	return c.doAction(ctx, "truco", map[string]any{})
}

func (c *Client) Accept(ctx context.Context) (Update, error) {
	return c.doAction(ctx, "accept", map[string]any{})
}

func (c *Client) Refuse(ctx context.Context) (Update, error) {
	return c.doAction(ctx, "refuse", map[string]any{})
}

func (c *Client) NewHand(ctx context.Context) (Update, error) {
	return c.doAction(ctx, "newHand", map[string]any{})
}

func (c *Client) SendChat(ctx context.Context, msg string) (Update, error) {
	return c.doAction(ctx, "sendChat", map[string]any{"message": msg})
}

func (c *Client) SendSignal(ctx context.Context, sig string) (Update, error) {
	return c.doAction(ctx, "sendSignal", map[string]any{"signal": sig})
}

func (c *Client) RequestRematch(ctx context.Context) (Update, error) {
	return c.doAction(ctx, "requestRematch", map[string]any{})
}

func (c *Client) PollEvents(ctx context.Context) (Update, error) {
	return c.doAction(ctx, "pollEvents", map[string]any{})
}

// StartStream subscribes to /api/stream (SSE) with automatic reconnect and
// pollEvents fallback when streaming is unavailable.
func (c *Client) StartStream(ctx context.Context) {
	c.mu.Lock()
	if c.closed || c.streamStop != nil {
		c.mu.Unlock()
		return
	}
	sctx, cancel := context.WithCancel(ctx)
	c.streamCtx = sctx
	c.streamStop = cancel
	c.streamWG.Add(1)
	c.mu.Unlock()

	go func() {
		defer c.streamWG.Done()
		c.streamLoop(sctx)
	}()
}

// Close stops streaming and closes the remote session best-effort.
func (c *Client) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	cancel := c.streamStop
	sid := c.sessionID
	c.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	c.streamWG.Wait()

	if sid != "" {
		cctx, ccancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer ccancel()
		var resp apiResponse
		_ = c.post(cctx, "closeSession", map[string]any{}, &resp)
	}
	return nil
}

func (c *Client) streamLoop(ctx context.Context) {
	backoff := 400 * time.Millisecond
	for {
		if ctx.Err() != nil {
			return
		}
		started := time.Now()
		err := c.consumeSSE(ctx)
		if ctx.Err() != nil {
			return
		}
		if time.Since(started) > 15*time.Second {
			backoff = 400 * time.Millisecond
		}
		if err != nil {
			// Fall back to a single poll tick and attempt session resume on 404.
			if errors.Is(err, errSessionMissing) {
				if rerr := c.tryResume(ctx); rerr != nil {
					c.emit(Update{Closed: true, Err: rerr})
					return
				}
			} else {
				_, _ = c.PollEvents(ctx)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 5*time.Second {
			backoff *= 2
		}
	}
}

var errSessionMissing = errors.New("session expired")

func (c *Client) consumeSSE(ctx context.Context) error {
	sid := c.getSessionID()
	if sid == "" {
		return errSessionMissing
	}
	u := fmt.Sprintf("%s/api/stream?session_id=%s", c.baseURL, url.QueryEscape(sid))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("X-Session-ID", sid)
	resp, err := c.sseClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return errSessionMissing
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("stream status %d", resp.StatusCode)
	}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	eventName := ""
	var dataLines []string
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if len(dataLines) > 0 && (eventName == "" || eventName == "state") {
				raw := strings.Join(dataLines, "\n")
				var parsed apiResponse
				if json.Unmarshal([]byte(raw), &parsed) == nil && parsed.OK {
					c.applyResponse(parsed)
				}
			}
			eventName = ""
			dataLines = dataLines[:0]
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		if strings.HasPrefix(line, "event:") {
			eventName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}
		if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	return scanner.Err()
}

func (c *Client) tryResume(ctx context.Context) error {
	c.mu.Lock()
	token := c.resumeToken
	c.mu.Unlock()
	if token == "" {
		return errSessionMissing
	}
	var resp apiResponse
	if err := c.post(ctx, "resumeSession", map[string]any{"resumeToken": token}, &resp); err != nil {
		return err
	}
	if !resp.OK || resp.SessionID == "" {
		return fmt.Errorf("resume failed: %s", resp.errorMessage())
	}
	c.mu.Lock()
	c.sessionID = resp.SessionID
	if resp.ResumeToken != "" {
		c.resumeToken = resp.ResumeToken
	}
	c.mu.Unlock()
	c.applyResponse(resp)
	return nil
}

func (c *Client) action(ctx context.Context, name string, payload map[string]any) error {
	_, err := c.doAction(ctx, name, payload)
	return err
}

func (c *Client) doAction(ctx context.Context, name string, payload map[string]any) (Update, error) {
	var resp apiResponse
	if err := c.post(ctx, name, payload, &resp); err != nil {
		return Update{}, err
	}
	if !resp.OK {
		return Update{}, fmt.Errorf("%s", resp.errorMessage())
	}
	return c.applyResponse(resp), nil
}

func (c *Client) post(ctx context.Context, action string, payload map[string]any, out *apiResponse) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/"+action, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Slim-Response", "1")
	if sid := c.getSessionID(); sid != "" && action != "createSession" && action != "resumeSession" {
		req.Header.Set("X-Session-ID", sid)
	}
	c.mu.Lock()
	lastRev := c.lastRev
	c.mu.Unlock()
	if (action == "pollEvents" || action == "snapshot") && lastRev != "" {
		req.Header.Set("X-Last-State-Rev", lastRev)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("invalid server response (%d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode >= 400 && out.OK {
		out.OK = false
		out.Error = fmt.Sprintf("http %d", resp.StatusCode)
	}
	return nil
}

func (c *Client) getSessionID() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sessionID
}

func (c *Client) applyResponse(resp apiResponse) Update {
	c.mu.Lock()
	if resp.Unchanged {
		u := c.state
		c.mu.Unlock()
		return u
	}
	if resp.Rev != "" {
		c.lastRev = resp.Rev
	}
	u := Update{
		Mode:         resp.Mode,
		Variant:      resp.Variant,
		AssignedSeat: -1,
		HostSeat:     -1,
		Events:       resp.Events,
	}
	if resp.Session != nil {
		if rc, _ := resp.Session["roomCode"].(string); rc != "" {
			u.RoomCode = rc
		} else if ik, _ := resp.Session["inviteKey"].(string); ik != "" {
			u.RoomCode = ik
		}
		if sc, _ := resp.Session["spectatorCode"].(string); sc != "" {
			u.SpectatorCode = sc
		}
		if n, ok := toInt(resp.Session["assignedSeat"]); ok {
			u.AssignedSeat = n
		}
		if n, ok := toInt(resp.Session["hostSeat"]); ok {
			u.HostSeat = n
		}
		if n, ok := toInt(resp.Session["numPlayers"]); ok {
			u.NumPlayers = n
		}
		if started, ok := resp.Session["started"].(bool); ok {
			u.Started = started
		}
		if rawSlots, ok := resp.Session["slots"].([]any); ok {
			for _, item := range rawSlots {
				if s, ok := item.(string); ok {
					u.Slots = append(u.Slots, s)
				} else {
					u.Slots = append(u.Slots, "")
				}
			}
		}
		if rawConn, ok := resp.Session["connected"].([]any); ok {
			for _, item := range rawConn {
				b, _ := item.(bool)
				u.Connected = append(u.Connected, b)
			}
		}
	}
	if u.RoomCode == "" && c.state.RoomCode != "" && strings.Contains(u.Mode, "host") {
		u.RoomCode = c.state.RoomCode
	}
	if u.RoomCode != "" {
		u.ShareURL = fmt.Sprintf("%s/?convite=%s", c.baseURL, url.QueryEscape(u.RoomCode))
	}
	if resp.Bundle != nil {
		u.Match = resp.Bundle.Match
		u.Actions = resp.Bundle.UI.Actions
		if u.Variant == "" {
			u.Variant = resp.Bundle.Variant
		}
	}
	c.state = u
	c.mu.Unlock()
	c.emit(u)
	return u
}

func (c *Client) emit(u Update) {
	select {
	case c.updates <- u:
	default:
		select {
		case <-c.updates:
		default:
		}
		select {
		case c.updates <- u:
		default:
		}
	}
}

type apiResponse struct {
	OK          bool                   `json:"ok"`
	Unchanged   bool                   `json:"unchanged"`
	Rev         string                 `json:"rev"`
	SessionID   string                 `json:"sessionId"`
	ResumeToken string                 `json:"resumeToken"`
	Mode        string                 `json:"mode"`
	Variant     string                 `json:"variant"`
	ErrorCode   string                 `json:"error_code"`
	Error       string                 `json:"error"`
	Session     map[string]any         `json:"session"`
	Events      []Event                `json:"events"`
	Bundle      *apiBundle             `json:"bundle"`
}

type apiBundle struct {
	Variant string          `json:"variant"`
	Match   *truco.Snapshot `json:"match"`
	UI      struct {
		Actions ActionFlags `json:"actions"`
	} `json:"ui"`
}

func (r apiResponse) errorMessage() string {
	if strings.TrimSpace(r.Error) != "" {
		return r.Error
	}
	if strings.TrimSpace(r.ErrorCode) != "" {
		return r.ErrorCode
	}
	return "request failed"
}

func toInt(v any) (int, bool) {
	switch n := v.(type) {
	case float64:
		return int(n), true
	case int:
		return n, true
	case json.Number:
		i, err := n.Int64()
		return int(i), err == nil
	default:
		return 0, false
	}
}
