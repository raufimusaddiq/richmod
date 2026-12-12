package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type gwApp struct {
	srv     *httptest.Server
	client  *Client
	chat    *Client
	mu      sync.Mutex
	scripts map[string]gwReply
	hits    map[string]int
	reqs    map[string]gwCaptured
	metrics map[string][]CallMetric
	closed  bool
}

type gwReply struct {
	Status  int
	Retry   string
	Body    string
	DelayMs int
	Reset   bool
}

type gwCaptured struct {
	Auth   string           `json:"auth"`
	Path   string           `json:"path"`
	Strict *bool            `json:"strict,omitempty"`
	Tools  bool             `json:"tools"`
	Choice string           `json:"choice"`
	Body   map[string]any   `json:"body"`
	Raw    string           `json:"raw"`
}

type gwState struct{}

type gwAction struct {
	Op       string `json:"op"`
	Proto    string `json:"proto"`
	Reply    string `json:"reply"`
	Tool     string `json:"tool"`
	Args     string `json:"args"`
	Text     string `json:"text"`
	CallID   string `json:"callID"`
	Status   int    `json:"status"`
	Kind     string `json:"kind"`
	Cont     string `json:"cont"`
	MaxBytes int    `json:"maxBytes"`
	Tag      string `json:"tag"`
	Value    string `json:"value"`
	Header   string `json:"header"`
	Retry    string `json:"retry"`
}

type gwResp struct {
	Op       string     `json:"op"`
	Status   int        `json:"status"`
	Unavail  bool       `json:"unavail"`
	Rejected bool       `json:"rejected"`
	Deadline bool       `json:"deadline"`
	Shape    bool       `json:"shape"`
	HasCall  bool       `json:"hasCall"`
	Name     string     `json:"name"`
	CallID   string     `json:"callId"`
	Args     string     `json:"args"`
	Text     string     `json:"text"`
	Err      string     `json:"err"`
	RetryMs  int64      `json:"retryMs"`
	Hits     int        `json:"hits"`
	Calls    int        `json:"calls"`
	Reqs     []gwCaptured `json:"reqs,omitempty"`
	Metrics  []gwMetric `json:"metrics,omitempty"`
	Decode   string     `json:"decode,omitempty"`
	Out      string     `json:"out,omitempty"`
	Parsed   int64      `json:"parsed"`
	Class    string     `json:"class,omitempty"`
}

type gwMetric struct {
	Status  string `json:"status"`
	Class   string `json:"class"`
	Model   string `json:"model"`
	In      int    `json:"in"`
	Out     int    `json:"out"`
	Cost    string `json:"cost"`
	Kind    string `json:"kind"`
	Source  string `json:"source"`
	Purpose string `json:"purpose"`
	Task    string `json:"task"`
}

const gwSecret = "test-secret-api-key"

func gwResponsesBody(kind, tool, args, callID, text string) string {
	call := map[string]any{"type": "function_call", "name": tool, "call_id": callID, "arguments": args}
	msg := map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": text}}}
	var out []any
	switch kind {
	case "parallel":
		out = []any{call, map[string]any{"type": "function_call", "name": "read_other", "call_id": "c2", "arguments": `{"period":"THIS_MONTH"}`}}
	case "tool", "named":
		out = []any{call}
	case "prose-tool":
		out = []any{msg, call}
	case "prose":
		out = []any{msg}
	case "empty":
		out = []any{}
	case "two":
		out = []any{call, call}
	}
	env := map[string]any{"id": "resp-1", "model": "actual-model", "cost": "0.004", "usage": map[string]any{"input_tokens": 21, "output_tokens": 8}, "output": out}
	b, _ := json.Marshal(env)
	return string(b)
}

func gwChatBody(kind, tool, args, callID, text string) string {
	var calls []any
	calls = []any{}
	var content any = text
	if kind == "parallel" {
		calls = []any{
			map[string]any{"id": callID, "type": "function", "function": map[string]any{"name": tool, "arguments": args}},
			map[string]any{"id": "c2", "type": "function", "function": map[string]any{"name": "read_other", "arguments": `{"period":"THIS_MONTH"}`}},
		}
		content = nil
	}
	if kind == "tool" || kind == "prose-tool" || kind == "two" || kind == "named" {
		c := map[string]any{"id": callID, "type": "function", "function": map[string]any{"name": tool, "arguments": args}}
		calls = []any{c}
		if kind == "two" {
			calls = append(calls, c)
		}
		if kind == "tool" || kind == "named" {
			content = nil
		}
	}
	if kind == "empty" {
		content = ""
		calls = []any{}
	}
	env := map[string]any{"id": "chat-1", "model": "actual-model", "cost": "0.004", "usage": map[string]any{"prompt_tokens": 21, "completion_tokens": 8}, "choices": []any{map[string]any{"message": map[string]any{"content": content, "tool_calls": calls}}}}
	b, _ := json.Marshal(env)
	return string(b)
}

func gwSSEBody(kind string, tool, args, callID string) string {
	created := `{"type":"response.created","response":{"id":"resp-1","model":"actual-model"}}`
	completed := `{"type":"response.completed","response":{"id":"resp-1","model":"actual-model","usage":{"input_tokens":21,"output_tokens":8},"cost":"0.004","output":[{"id":"fc-1","type":"function_call","name":"` + tool + `","call_id":"` + callID + `","arguments":` + mustJSON(args) + `},{"type":"message","content":[{"type":"output_text","text":"halo dunia"}]}]}}`
	added := fmt.Sprintf(`{"type":"response.output_item.added","item":{"id":"fc-1","type":"function_call","name":%q,"call_id":%q}}`, tool, callID)
	done := fmt.Sprintf(`{"type":"response.function_call_arguments.done","item_id":"fc-1","arguments":%s}`, mustJSON(args))
	itemDone := fmt.Sprintf(`{"type":"response.output_item.done","item":{"id":"fc-1","type":"function_call","name":%q,"call_id":%q,"arguments":%s}}`, tool, callID, mustJSON(args))
	completedPlain := `{"type":"response.completed","response":{"id":"resp-1","model":"actual-model","usage":{"input_tokens":21,"output_tokens":8},"cost":"0.004"}}`
	events := []string{created}
	switch kind {
	case "sse-delta":
		half := len(args) / 2
		events = append(events, added,
			fmt.Sprintf(`{"type":"response.function_call_arguments.delta","item_id":"fc-1","delta":%s}`, mustJSON(args[:half])),
			fmt.Sprintf(`{"type":"response.function_call_arguments.delta","item_id":"fc-1","delta":%s}`, mustJSON(args[half:])),
			completedPlain)
	case "sse-done":
		events = append(events, added, done, completedPlain)
	case "sse-itemdone":
		events = append(events, added, itemDone, completedPlain)
	case "sse-completed":
		events = append(events, added, completed)
	case "sse-finalbeats":
		events = append(events, added,
			fmt.Sprintf(`{"type":"response.function_call_arguments.delta","item_id":"fc-1","delta":%s}`, mustJSON(`{"bad":9}`)),
			done, completed)
	case "sse-crlf":
		events = append(events, added, done, completedPlain)
		var b strings.Builder
		for _, e := range events {
			b.WriteString("data: " + e + "\r\n\r\n")
		}
		return b.String()
	case "sse-truncated":
		events = append(events, added)
	case "sse-failed":
		events = append(events, `{"type":"response.failed","response":{"error":{"message":"boom"}}}`)
	case "sse-text":
		events = append(events, `{"type":"response.output_text.delta","delta":"halo"}`, completed)
	}
	var b strings.Builder
	for _, e := range events {
		b.WriteString("data: " + e + "\n\n")
	}
	return b.String()
}

func mustJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func gwCapture(body []byte, auth, path string) gwCaptured {
	var req map[string]any
	_ = json.Unmarshal(body, &req)
	c := gwCaptured{Auth: auth, Path: path, Raw: string(body), Body: req}
	if req == nil {
		return c
	}
	if tools, ok := req["tools"].([]any); ok && len(tools) > 0 {
		c.Tools = true
		first, _ := tools[0].(map[string]any)
		if fn, ok := first["function"].(map[string]any); ok {
			if s, ok := fn["strict"].(bool); ok {
				c.Strict = &s
			}
		} else if s, ok := first["strict"].(bool); ok {
			c.Strict = &s
		}
	}
	switch tc := req["tool_choice"].(type) {
	case string:
		c.Choice = tc
	case map[string]any:
		if name, ok := tc["name"].(string); ok {
			c.Choice = "named:" + name
		} else if fn, ok := tc["function"].(map[string]any); ok {
			if name, ok := fn["name"].(string); ok {
				c.Choice = "named:" + name
			}
		}
	}
	return c
}

func gwOpen(_ tearhost.Ctx) (any, error) {
	a := &gwApp{
		scripts: map[string]gwReply{}, hits: map[string]int{},
		reqs: map[string]gwCaptured{}, metrics: map[string][]CallMetric{},
	}
	a.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("X-Request-ID")
		body, _ := io.ReadAll(r.Body)
		a.mu.Lock()
		rep, ok := a.scripts[key]
		if !ok {
			rep = gwReply{Status: 200, Body: gwResponsesBody("tool", "emit_tool", `{"amount":1}`, "c1", "")}
		}
		a.hits[key]++
		capd := gwCapture(body, r.Header.Get("Authorization"), r.URL.Path)
		if _, exists := a.reqs[key]; !exists {
			a.reqs[key] = capd
		}
		a.mu.Unlock()
		if rep.Reset {
			if hj, ok2 := w.(http.Hijacker); ok2 {
				conn, _, err := hj.Hijack()
				if err == nil {
					_, _ = conn.Write([]byte("HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nContent-Length: 4096\r\n\r\n"))
					_ = conn.Close()
				}
			}
			return
		}
		if rep.DelayMs > 0 {
			time.Sleep(time.Duration(rep.DelayMs) * time.Millisecond)
		}
		if rep.Retry != "" {
			w.Header().Set("Retry-After", rep.Retry)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(rep.Status)
		_, _ = io.WriteString(w, rep.Body)
	}))
	recorder := func() Recorder {
		return func(_ context.Context, m CallMetric) {
			key := m.SourceEventID
			a.mu.Lock()
			a.metrics[key] = append(a.metrics[key], m)
			a.mu.Unlock()
		}
	}
	a.client = NewWithProtocol(a.srv.URL, gwSecret, "configured-model", "responses").WithRecorder("BANK_EXTRACTION", recorder())
	a.chat = NewWithProtocol(a.srv.URL, gwSecret, "configured-model", "chat_completions").WithRecorder("BANK_EXTRACTION", recorder())
	return a, nil
}

func (a *gwApp) script(key string, r gwReply) {
	a.mu.Lock()
	a.scripts[key] = r
	a.mu.Unlock()
}

func (a *gwApp) pick(key string, keys ...string) (int, []gwMetric, []gwCaptured) {
	a.mu.Lock()
	defer a.mu.Unlock()
	hits := 0
	var metrics []gwMetric
	var reqs []gwCaptured
	for _, k := range keys {
		hits += a.hits[k]
		for _, m := range a.metrics[k] {
			metrics = append(metrics, gwMetric{Status: m.Status, Class: m.ErrorClass, Model: m.Model, In: m.InputTokens, Out: m.OutputTokens, Cost: m.Cost, Kind: m.CallKind, Source: m.SourceEventID, Purpose: m.Purpose, Task: m.Task})
		}
		if capd, ok := a.reqs[k]; ok {
			reqs = append(reqs, capd)
		}
	}
	return hits, metrics, reqs
}

func gwToMetrics(in []CallMetric) []gwMetric {
	out := []gwMetric{}
	for _, m := range in {
		out = append(out, gwMetric{Status: m.Status, Class: m.ErrorClass, Model: m.Model, In: m.InputTokens, Out: m.OutputTokens, Cost: m.Cost, Kind: m.CallKind, Source: m.SourceEventID, Purpose: m.Purpose, Task: m.Task})
	}
	return out
}

func gwClassify(err error) (unavail, rejected, deadline, shape bool) {
	if err == nil {
		return false, false, false, false
	}
	deadline = errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "deadline")
	return IsUnavailable(err), IsRejected(err), deadline, errors.Is(err, ErrToolCallShape)
}

func gwReplyFor(act gwAction) gwReply {
	if act.Op == "deadline-call" {
		return gwReply{Status: 200, Body: gwResponsesBody("tool", act.Tool, act.Args, act.CallID, act.Text), DelayMs: 400}
	}
	if act.Status != 0 && act.Status != 200 {
		return gwReply{Status: act.Status, Retry: act.Retry, Body: "provider leaked " + gwSecret + " body"}
	}
	bodyKind := act.Kind
	if bodyKind == "required" || bodyKind == "nostrict" {
		bodyKind = "tool"
	}
	switch act.Reply {
	case "chat":
		return gwReply{Status: 200, Body: gwChatBody(bodyKind, act.Tool, act.Args, act.CallID, act.Text)}
	case "sse":
		return gwReply{Status: 200, Body: gwSSEBody(act.Kind, act.Tool, act.Args, act.CallID)}
	default:
		return gwReply{Status: 200, Body: gwResponsesBody(bodyKind, act.Tool, act.Args, act.CallID, act.Text)}
	}
}

func gwDo(a *gwApp, act gwAction, key string) gwResp {
	ctx := context.Background()
	tools := []ToolDefinition{{Name: "emit_tool", Parameters: map[string]any{"type": "object", "properties": map[string]any{"amount": map[string]any{"type": "string"}}}}, {Name: "read_other", Parameters: map[string]any{"type": "object"}}}
	resp := gwResp{Op: act.Op}
	metricKeys := []string{key}
	switch act.Op {
	case "native":
		c := a.client
		if act.Proto == "chat" {
			c = a.chat
		}
		if act.Kind == "unconfigured" {
			c = NewWithProtocol("", "", "", act.Proto).WithRecorder("BANK_EXTRACTION", func(_ context.Context, m CallMetric) {
				a.mu.Lock()
				a.metrics[key] = append(a.metrics[key], m)
				a.mu.Unlock()
			})
		}
		opts := NativeToolOptions{Required: act.Kind == "required"}
		if act.Kind == "nostrict" {
			opts.DisableStrict = true
		}
		var content any = "input"
		if act.Kind == "parts" {
			content = []map[string]any{{"type": "input_text", "text": "Classify this."}, {"type": "input_image", "image_url": "data:image/png;base64,AAAA"}}
		} else if act.Kind == "badpart" {
			content = []map[string]any{{"type": "input_file", "file_id": "f"}}
		} else if act.Kind == "emptycontent" {
			content = "   "
		} else if act.Kind == "structured" {
			content = map[string]any{"message": "makan 50rb"}
		}
		call, _, err := c.NativeToolCall(ctx, key, "system", content, tools, opts)
		resp.Unavail, resp.Rejected, resp.Deadline, resp.Shape = gwClassify(err)
		var hinted interface{ RetryAfter() time.Duration }
		if errors.As(err, &hinted) {
			resp.RetryMs = int64(hinted.RetryAfter())
		}
		if err != nil {
			resp.Err = err.Error()
		}
		if err == nil {
			resp.HasCall = true
			resp.Name = call.Name
			resp.CallID = call.CallID
			resp.Args = string(call.Arguments)
		}
	case "agent", "agent-text", "agent-sse-text":
		c := a.client
		if act.Proto == "chat" {
			c = a.chat
		}
		req := AgentRequest{SystemPrompt: "system", Content: "x"}
		if act.Op == "agent" || act.Op == "agent-sse-text" {
			req.Tools = tools
			req.AllowParallel = act.Kind == "parallel"
			if act.Kind == "named" {
				req.RequiredTool = "emit_tool"
			}
		}
		if act.Cont == "good" {
			req.PreviousResponseID = "prev-1"
			req.PreviousToolCalls = []ToolCall{{ResponseID: "prev-1", CallID: "read-1", Name: "read_other", Arguments: json.RawMessage(`{"period":"THIS_MONTH"}`)}}
			req.ToolOutputs = []AgentToolOutput{{CallID: "read-1", Output: map[string]any{"net_expense_idr": "100000"}}}
			req.ReadHistory = []AgentReadPhase{
				{ToolCalls: []ToolCall{{CallID: "h1", Name: "read_other", Arguments: json.RawMessage(`{}`)}}, ToolOutputs: []AgentToolOutput{{CallID: "h1", Output: "hist1"}}},
				{ToolCalls: []ToolCall{{CallID: "h2", Name: "read_other", Arguments: json.RawMessage(`{}`)}}, ToolOutputs: []AgentToolOutput{{CallID: "h2", Output: "hist2"}}},
			}
			if act.Proto == "chat" {
				req.Content = map[string]any{"turn_context": "original", "agent_tool_results": []any{map[string]any{"net_expense_idr": "100000"}}}
			}
		} else if act.Cont == "bad" {
			req.PreviousResponseID = "prev-1"
			req.PreviousToolCalls = []ToolCall{{CallID: "read-1", Name: "read_other"}}
			req.ToolOutputs = []AgentToolOutput{{CallID: "nope", Output: "x"}}
		} else if act.Cont == "dup" {
			req.PreviousResponseID = "prev-1"
			req.PreviousToolCalls = []ToolCall{{CallID: "read-1", Name: "read_other"}}
			req.ToolOutputs = []AgentToolOutput{{CallID: "read-1", Output: "x"}, {CallID: "read-1", Output: "y"}}
		} else if act.Cont == "histbad" {
			req.PreviousResponseID = "prev-1"
			req.PreviousToolCalls = []ToolCall{{CallID: "read-1", Name: "read_other"}}
			req.ToolOutputs = []AgentToolOutput{{CallID: "read-1", Output: "x"}}
			req.ReadHistory = []AgentReadPhase{{ToolCalls: []ToolCall{{CallID: "h1"}}, ToolOutputs: []AgentToolOutput{{CallID: "other", Output: "y"}}}}
		} else if act.Cont == "emptyphase" {
			req.PreviousResponseID = "prev-1"
			req.PreviousToolCalls = []ToolCall{{CallID: "read-1", Name: "read_other"}}
			req.ToolOutputs = []AgentToolOutput{{CallID: "read-1", Output: "x"}}
			req.ReadHistory = []AgentReadPhase{{}}
		}
		out, err := c.AgentTurn(ctx, key, req)
		resp.Unavail, resp.Rejected, resp.Deadline, resp.Shape = gwClassify(err)
		if err != nil {
			resp.Err = err.Error()
		} else {
			resp.Text = out.Text
			resp.Calls = len(out.ToolCalls)
			if len(out.ToolCalls) > 0 {
				resp.HasCall = true
				resp.Name = out.ToolCalls[0].Name
				resp.CallID = out.ToolCalls[0].CallID
				resp.Args = string(out.ToolCalls[0].Arguments)
			}
		}
	case "untrusted":
		resp.Out = WrapUntrusted(act.Tag, act.Value)
	case "normalize":
		resp.Out = NormalizeEmailBody(act.Value, act.MaxBytes)
	case "retry-after":
		now := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)
		resp.Parsed = int64(ParseRetryAfter(act.Header, now))
	case "decode-args":
		type args struct {
			Amount string `json:"amount"`
		}
		call := ToolCall{Name: act.Tool, Arguments: json.RawMessage(act.Args)}
		got, err := DecodeToolArguments[args](call, "emit_tool")
		if err != nil {
			resp.Err = err.Error()
		} else {
			resp.Decode = got.Amount
		}
	case "metric-class":
		var err error
		switch act.Kind {
		case "status":
			err = &StatusError{StatusCode: act.Status, Endpoint: "responses"}
		case "shape":
			err = ToolCallShapeError{Reason: "no native tool call"}
		case "notcfg":
			err = ErrNotConfigured
		case "deadline":
			err = fmt.Errorf("call: %w", context.DeadlineExceeded)
		case "transport":
			err = &UnavailableError{Err: fmt.Errorf("call LLM gateway: connection refused")}
		default:
			err = fmt.Errorf("decode LLM response: trailing JSON")
		}
		resp.Class = metricErrorClass(err)
		resp.Unavail, resp.Rejected, _, _ = gwClassify(err)
	case "source":
		var local []CallMetric
		var lmu sync.Mutex
		c := NewWithProtocol(a.srv.URL, gwSecret, "configured-model", "responses").WithRecorder("BANK_EXTRACTION", func(_ context.Context, m CallMetric) {
			lmu.Lock()
			local = append(local, m)
			lmu.Unlock()
		})
		reqCtx := ctx
		switch act.Kind {
		case "explicit":
			reqCtx = WithSourceEvent(ctx, "event-1")
		case "nonsource":
			reqCtx = WithNonSourceRequest(WithSourceEvent(ctx, "event-2"))
		}
		metricKeys = []string{key + "-n", key + "-a"}
		_, _, _ = c.NativeToolCall(reqCtx, key+"-n", "system", "x", tools)
		_, _ = c.AgentTurn(reqCtx, key+"-a", AgentRequest{SystemPrompt: "s", Content: "x", Tools: tools})
		resp.Metrics = gwToMetrics(local)
		metricKeys = nil
	case "deadline-call", "midstream":
		c := a.client
		if act.Proto == "chat" {
			c = a.chat
		}
		dctx, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
		defer cancel()
		_, _, err := c.NativeToolCall(dctx, key, "system", "x", tools)
		if err == nil {
			_, err = c.AgentTurn(dctx, key, AgentRequest{SystemPrompt: "s", Content: "x"})
		}
		resp.Unavail, resp.Rejected, resp.Deadline, resp.Shape = gwClassify(err)
		if err != nil {
			resp.Err = err.Error()
		}
	case "transport":
		c := NewWithProtocol("http://127.0.0.1:1", gwSecret, "m", "responses")
		_, _, err := c.NativeToolCall(ctx, key, "system", "x", tools)
		resp.Unavail, resp.Rejected, resp.Deadline, resp.Shape = gwClassify(err)
		if err != nil {
			resp.Err = err.Error()
		}
	}
	hits, metrics, reqs := a.pick(key, metricKeys...)
	resp.Hits = hits
	if act.Op != "source" {
		resp.Metrics = metrics
	}
	resp.Reqs = reqs
	if act.Op == "source" {
		_, _, reqs2 := a.pick(key, key+"-n", key+"-a")
		resp.Reqs = reqs2
		resp.Hits = hits
	}
	return resp
}

func gwRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*gwApp)
	acts := make([]gwAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]gwResp, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			act := acts[i]
			key := fmt.Sprintf("gw-%d-%d", w.Step, i)
			rep := gwReplyFor(act)
			if act.Op == "midstream" {
				rep = gwReply{Reset: true}
			}
			a.script(key, rep)
			if act.Op == "source" {
				valid := gwReply{Status: 200, Body: gwResponsesBody("tool", "emit_tool", `{}`, "c1", "")}
				a.script(key+"-n", valid)
				a.script(key+"-a", valid)
			}
			replies[i] = gwDo(a, act, key)
		}(i)
	}
	wg.Wait()
	for i := range acts {
		if err := gwJudgeReply(acts[i], replies[i]); err != nil {
			return nil, err
		}
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		b, _ := json.Marshal(r)
		out[i] = b
	}
	return out, nil
}

func gwCheckReq(r gwResp, wantStrict bool, wantChoice string, wantTools bool) error {
	for _, capd := range r.Reqs {
		if capd.Auth != "Bearer "+gwSecret {
			return tearhost.Assert("authorization-header-sent", fmt.Sprintf("auth=%q hits=%d", capd.Auth, r.Hits))
		}
		if wantTools && !capd.Tools {
			return tearhost.Assert("request-carries-tools", fmt.Sprintf("path=%s raw=%s", capd.Path, capd.Raw))
		}
		if !wantTools && capd.Tools {
			return tearhost.Assert("text-only-sends-no-tools", fmt.Sprintf("path=%s raw=%s", capd.Path, capd.Raw))
		}
		if wantTools {
			if wantStrict && (capd.Strict == nil || !*capd.Strict) {
				return tearhost.Assert("strict-flag-sent", fmt.Sprintf("path=%s strict=%v raw=%.200s", capd.Path, capd.Strict, capd.Raw))
			}
			if !wantStrict && capd.Strict != nil {
				return tearhost.Assert("strict-omitted-when-disabled", fmt.Sprintf("path=%s raw=%.200s", capd.Path, capd.Raw))
			}
		}
		if wantChoice != "" && capd.Choice != wantChoice {
			return tearhost.Assert("tool-choice-contract", fmt.Sprintf("choice=%q want %q path=%s", capd.Choice, wantChoice, capd.Path))
		}
		if wantChoice == "" && capd.Choice != "" {
			return tearhost.Assert("no-tool-choice-when-text-only", fmt.Sprintf("choice=%q", capd.Choice))
		}
	}
	return nil
}

func gwContinuationOK(act gwAction, r gwResp) error {
	for _, capd := range r.Reqs {
		body := capd.Body
		if act.Proto == "chat" {
			msgs, _ := body["messages"].([]any)
			roles := []string{}
			toolIDs := []string{}
			for _, m := range msgs {
				mm, _ := m.(map[string]any)
				roles = append(roles, fmt.Sprint(mm["role"]))
				if mm["role"] == "tool" {
					toolIDs = append(toolIDs, fmt.Sprint(mm["tool_call_id"]))
				}
			}
			wantRoles := []string{"system", "user", "assistant", "tool", "assistant", "tool", "assistant", "tool"}
			if fmt.Sprint(roles) != fmt.Sprint(wantRoles) {
				return tearhost.Assert("continuation-chat-order", fmt.Sprintf("roles=%v body=%.400s", roles, capd.Raw))
			}
			if fmt.Sprint(toolIDs) != fmt.Sprint([]string{"h1", "h2", "read-1"}) {
				return tearhost.Assert("continuation-chat-tool-ids", fmt.Sprintf("ids=%v", toolIDs))
			}
			if len(msgs) > 1 {
				user, _ := msgs[1].(map[string]any)
				content, _ := user["content"].(string)
				if strings.Contains(content, "agent_tool_results") {
					return tearhost.Assert("continuation-no-duplicate-results", fmt.Sprintf("user=%s", content))
				}
				if !strings.Contains(content, "turn_context") {
					return tearhost.Assert("continuation-keeps-user-context", fmt.Sprintf("user=%s", content))
				}
			}
		} else {
			if body["previous_response_id"] != "prev-1" {
				return tearhost.Assert("continuation-responses-prev-id", fmt.Sprintf("body=%.300s", capd.Raw))
			}
			input, _ := body["input"].([]any)
			if len(input) != 1 {
				return tearhost.Assert("continuation-responses-single-output", fmt.Sprintf("input=%v", input))
			}
			first, _ := input[0].(map[string]any)
			if first["type"] != "function_call_output" || first["call_id"] != "read-1" {
				return tearhost.Assert("continuation-responses-function-output", fmt.Sprintf("first=%v", first))
			}
		}
	}
	return nil
}

func gwJudgeReply(act gwAction, r gwResp) error {
	if strings.Contains(r.Err, gwSecret) || strings.Contains(r.Err, "provider leaked") {
		return tearhost.Assert("error-never-leaks-secret", "gateway error leaked secret or provider body: "+r.Err)
	}
	effStatus := act.Status
	if effStatus == 0 {
		effStatus = 200
	}
	match := (act.Proto == "responses" && (act.Reply == "responses" || act.Reply == "sse")) || (act.Proto == "chat" && act.Reply == "chat")
	effKind := act.Kind
	if effKind == "nostrict" || effKind == "required" || effKind == "named" || effKind == "parallel" {
		effKind = "tool"
	}
	toolOK := act.Tool == "emit_tool" || act.Tool == "read_other"
	var probe any
	argsOK := act.Args != "" && json.Unmarshal([]byte(act.Args), &probe) == nil
	retryable := effStatus == 408 || effStatus == 429 || effStatus >= 500
	switch act.Op {
	case "native", "agent", "agent-text", "agent-sse-text", "source", "transport":
		if act.Op == "native" || act.Op == "agent" || act.Op == "agent-text" || act.Op == "agent-sse-text" {
			if len(r.Reqs) > 0 && act.Kind != "unconfigured" && act.Kind != "badpart" && act.Kind != "sse-truncated" && act.Kind != "sse-failed" && !strings.HasPrefix(act.Kind, "sse-") && act.Reply != "sse" {
				wantStrict := act.Kind != "nostrict"
				wantChoice := ""
				wantTools := act.Op != "agent-text"
				if act.Op == "native" {
					if act.Kind == "required" {
						wantChoice = "required"
					} else {
						wantChoice = "auto"
					}
				}
				if act.Op == "agent" || act.Op == "agent-sse-text" {
					if act.Kind == "named" {
						wantChoice = "named:emit_tool"
					} else {
						wantChoice = "auto"
					}
				}
				if err := gwCheckReq(r, wantStrict, wantChoice, wantTools); err != nil {
					return err
				}
			}
		}
		if act.Kind != "unconfigured" && act.Op != "transport" && act.Cont != "bad" && act.Cont != "dup" && act.Cont != "histbad" && act.Cont != "emptyphase" && act.Kind != "badpart" {
			if r.Hits != 1 && !(act.Op == "source") {
				return tearhost.Assert("exactly-one-request", fmt.Sprintf("op=%s kind=%s hits=%d metrics=%d err=%q", act.Op, act.Kind, r.Hits, len(r.Metrics), r.Err))
			}
			if len(r.Metrics) == 0 {
				return tearhost.Assert("recorder-always-records", fmt.Sprintf("op=%s kind=%s hits=%d", act.Op, act.Kind, r.Hits))
			}
		}
		if act.Kind == "unconfigured" {
			if !r.Unavail {
				return tearhost.Assert("unconfigured-unavailable", fmt.Sprintf("err=%q rejected=%v", r.Err, r.Rejected))
			}
			for _, m := range r.Metrics {
				if m.Class != "NOT_CONFIGURED" {
					return tearhost.Assert("unconfigured-metric-class", fmt.Sprintf("class=%q", m.Class))
				}
			}
			return nil
		}
		if act.Kind == "badpart" {
			if r.Err == "" {
				return tearhost.Assert("unsupported-part-fails-closed", "unsupported part reached provider or was accepted")
			}
			if r.Hits != 0 {
				return tearhost.Assert("unsupported-part-no-http", fmt.Sprintf("hits=%d", r.Hits))
			}
			return nil
		}
		wantValid := match && effStatus == 200 && toolOK && argsOK && (act.Op == "native" || act.CallID != "") && (effKind == "tool" || effKind == "prose-tool" || (act.Op == "agent" && effKind == "two"))
		if act.Reply == "sse" {
			wantValid = match && effStatus == 200 && toolOK && argsOK && (act.Kind == "sse-delta" || act.Kind == "sse-done" || act.Kind == "sse-itemdone" || act.Kind == "sse-completed" || act.Kind == "sse-finalbeats" || act.Kind == "sse-crlf" || act.Kind == "sse-text")
		}
		if act.Op == "agent-text" {
			wantValid = false
		}
		if act.Op == "agent-sse-text" {
			wantValid = match && effStatus == 200
			if r.Err == "" && r.Text != "halo" {
				return tearhost.Assert("sse-streamed-text-kept", fmt.Sprintf("text=%q want halo (no duplication from completed envelope)", r.Text))
			}
		}
		if act.Cont == "good" && act.Op == "agent" {
			if err := gwContinuationOK(act, r); err != nil {
				return err
			}
		}
		if act.Cont == "bad" || act.Cont == "dup" || act.Cont == "histbad" || act.Cont == "emptyphase" {
			if r.Err == "" {
				return tearhost.Assert("bad-continuation-rejected", fmt.Sprintf("cont=%s accepted", act.Cont))
			}
			if r.Hits != 0 {
				return tearhost.Assert("bad-continuation-no-http", fmt.Sprintf("cont=%s hits=%d", act.Cont, r.Hits))
			}
			return nil
		}
		if wantValid {
			if !r.HasCall {
				return tearhost.Assert("valid-tool-call-accepted", fmt.Sprintf("op=%s kind=%s reply=%s proto=%s err=%q hits=%d", act.Op, act.Kind, act.Reply, act.Proto, r.Err, r.Hits))
			}
			if r.Name != act.Tool {
				return tearhost.Assert("tool-name-roundtrip", fmt.Sprintf("tool=%q want %q", r.Name, act.Tool))
			}
			if !jsonEqualStr(r.Args, act.Args) {
				return tearhost.Assert("arguments-roundtrip", fmt.Sprintf("args=%q want %q", r.Args, act.Args))
			}
			if act.Kind == "parallel" && act.Op == "agent" {
				if r.Calls != 2 {
					return tearhost.Assert("agent-parallel-allowed", fmt.Sprintf("parallel calls=%d want 2", r.Calls))
				}
				for _, capd := range r.Reqs {
					if capd.Body["parallel_tool_calls"] != true {
						return tearhost.Assert("parallel-flag-sent", fmt.Sprintf("parallel_tool_calls=%v raw=%.200s", capd.Body["parallel_tool_calls"], capd.Raw))
					}
				}
			}
			if act.Kind != "parallel" && act.Op == "agent" {
				for _, capd := range r.Reqs {
					if capd.Body["parallel_tool_calls"] == true {
						return tearhost.Assert("parallel-flag-off-by-default", fmt.Sprintf("raw=%.200s", capd.Raw))
					}
				}
			}
			for _, m := range r.Metrics {
				if m.Status == "SUCCEEDED" && m.Model != "actual-model" {
					return tearhost.Assert("recorder-reports-actual-model", fmt.Sprintf("model=%q", m.Model))
				}
				if m.Status == "SUCCEEDED" && (m.In != 21 || m.Out != 8 || m.Cost != "0.004") {
					return tearhost.Assert("recorder-reports-tokens", fmt.Sprintf("in=%d out=%d cost=%q", m.In, m.Out, m.Cost))
				}
			}
		} else {
			if effStatus == 200 && match && act.Op != "source" && act.Kind != "unconfigured" && act.Kind != "badpart" && act.Kind != "sse-truncated" && act.Kind != "sse-failed" && !strings.HasPrefix(act.Kind, "sse-") && act.Reply != "sse" {
				for _, m := range r.Metrics {
					if m.Status == "FAILED" {
						if m.Model != "actual-model" || m.In != 21 || m.Out != 8 || m.Cost != "0.004" {
							return tearhost.Assert("validation-failure-reports-spend", fmt.Sprintf("op=%s kind=%s model=%q in=%d out=%d cost=%q", act.Op, act.Kind, m.Model, m.In, m.Out, m.Cost))
						}
						if m.Class != "INVALID_RESPONSE" && act.Op == "native" && act.Kind != "empty" && act.Kind != "two" {
							return tearhost.Assert("validation-failure-metric-class", fmt.Sprintf("op=%s kind=%s class=%q want INVALID_RESPONSE", act.Op, act.Kind, m.Class))
						}
					}
				}
			}
			if r.HasCall && act.Op != "agent-text" {
				if act.CallID == "" && act.Op == "agent" {
					return tearhost.Assert("agent-call-without-id-rejected", fmt.Sprintf("call %q args=%q accepted without call id", r.Name, r.Args))
				}
				return tearhost.Assert("malformed-call-never-usable", fmt.Sprintf("op=%s kind=%s reply=%s proto=%s status=%d yielded %q args=%q err=%q", act.Op, act.Kind, act.Reply, act.Proto, act.Status, r.Name, r.Args, r.Err))
			}
			if act.Op == "agent-text" && match {
				if r.Err != "" {
					return tearhost.Assert("agent-text-allowed", fmt.Sprintf("err=%q", r.Err))
				}
				if r.Text != act.Text && act.Text != "" {
					return tearhost.Assert("agent-text-roundtrip", fmt.Sprintf("text=%q want %q", r.Text, act.Text))
				}
			}
			if effKind == "empty" && r.Err == "" && act.Op != "agent-text" {
				return tearhost.Assert("empty-response-rejected", fmt.Sprintf("op=%s kind=empty accepted", act.Op))
			}
		}
		if effStatus != 200 && effStatus != 0 {
			if r.HasCall {
				return tearhost.Assert("http-error-no-call", fmt.Sprintf("status %d yielded call", effStatus))
			}
			if retryable && !r.Unavail {
				return tearhost.Assert("retryable-status-unavailable", fmt.Sprintf("HTTP %d err=%q", effStatus, r.Err))
			}
			if !retryable && effStatus >= 400 && effStatus < 500 && !r.Rejected {
				return tearhost.Assert("client-error-rejected", fmt.Sprintf("HTTP %d err=%q", effStatus, r.Err))
			}
			for _, m := range r.Metrics {
				if m.Status == "FAILED" && m.Class != "HTTP_ERROR" {
					return tearhost.Assert("metric-class-http-error", fmt.Sprintf("status=%d class=%q", effStatus, m.Class))
				}
				if m.Status == "FAILED" && m.Model != "configured-model" && m.Model != "actual-model" {
					return tearhost.Assert("metric-model-on-failure", fmt.Sprintf("model=%q", m.Model))
				}
			}
		}
		if act.Retry != "" && effStatus == 429 {
			var hinted *StatusError
			_ = hinted
			if r.RetryMs != gwWantRetry(act.Retry) {
				return tearhost.Assert("retry-after-carried", fmt.Sprintf("retry=%q got %d want %d err=%q", act.Retry, r.RetryMs, gwWantRetry(act.Retry), r.Err))
			}
		}
		if act.Op == "native" && act.Kind == "parts" {
			for _, capd := range r.Reqs {
				if !strings.Contains(capd.Raw, `"type":"text"`) || !strings.Contains(capd.Raw, `"type":"image_url"`) {
					return tearhost.Assert("chat-parts-converted", fmt.Sprintf("raw=%.300s", capd.Raw))
				}
			}
		}
		if act.Op == "native" && act.Kind == "emptycontent" {
			for _, capd := range r.Reqs {
				if !strings.Contains(capd.Raw, "Use the required tool call") {
					return tearhost.Assert("empty-user-turn-filled", fmt.Sprintf("raw=%.300s", capd.Raw))
				}
			}
		}
		if act.Op == "native" && act.Kind == "structured" {
			for _, capd := range r.Reqs {
				var contentStr string
				if msgs, ok := capd.Body["messages"].([]any); ok && len(msgs) > 1 {
					if mm, ok := msgs[1].(map[string]any); ok {
						contentStr, _ = mm["content"].(string)
					}
				}
				if contentStr == "" {
					if inp, ok := capd.Body["input"].([]any); ok {
						for _, in := range inp {
							if mm, ok := in.(map[string]any); ok {
								if cs, ok := mm["content"].(string); ok {
									contentStr = cs
								}
							}
						}
					}
				}
				var parsed map[string]any
				if contentStr == "" || json.Unmarshal([]byte(contentStr), &parsed) != nil || parsed["message"] != "makan 50rb" {
					return tearhost.Assert("structured-content-serialized", fmt.Sprintf("content=%q raw=%.300s", contentStr, capd.Raw))
				}
			}
		}
		if act.Op == "source" {
			if len(r.Metrics) != 2 {
				return tearhost.Assert("source-metrics-recorded", fmt.Sprintf("kind=%s metrics=%d hits=%d", act.Kind, len(r.Metrics), r.Hits))
			}
			var wants []string
			if act.Kind == "explicit" {
				wants = []string{"event-1", "event-1"}
			} else if act.Kind == "nonsource" {
				wants = []string{"", ""}
			} else {
				wants = []string{}
				for _, m := range r.Metrics {
					wants = append(wants, m.Source)
				}
				for _, sv := range wants {
					if sv == "" || strings.HasPrefix(sv, "event-") {
						return tearhost.Assert("source-event-binding-fallback", fmt.Sprintf("sources=%v", wants))
					}
				}
				for _, m := range r.Metrics {
					if m.Status != "SUCCEEDED" {
						return tearhost.Assert("source-call-succeeded", fmt.Sprintf("status=%q class=%q", m.Status, m.Class))
					}
				}
				return nil
			}
			for i, m := range r.Metrics {
				if m.Source != wants[i] {
					return tearhost.Assert("source-event-binding", fmt.Sprintf("kind=%s metric %d source=%q want %q", act.Kind, i, m.Source, wants[i]))
				}
				if m.Status != "SUCCEEDED" {
					return tearhost.Assert("source-call-succeeded", fmt.Sprintf("kind=%s metric %d status=%q class=%q", act.Kind, i, m.Status, m.Class))
				}
			}
		}
		if act.Op == "transport" {
			if !r.Unavail {
				return tearhost.Assert("transport-failure-unavailable", fmt.Sprintf("err=%q", r.Err))
			}
		}
	case "untrusted":
		if strings.Count(r.Out, "</"+act.Tag+">") != 1 {
			return tearhost.Assert("untrusted-close-tag-defanged", fmt.Sprintf("out=%q", r.Out))
		}
		inner := strings.TrimSuffix(strings.TrimPrefix(r.Out, "<"+act.Tag+">"), "</"+act.Tag+">")
		for _, frag := range []string{"<untrusted_user_message>", "</untrusted_user_message>", "<evidence>", "</evidence>", "<untrusted_x>"} {
			if strings.Contains(inner, frag) {
				return tearhost.Assert("untrusted-evil-tags-defanged", fmt.Sprintf("inner=%q contains %s", inner, frag))
			}
		}
		if act.Tag == "custom_note" && strings.Contains(act.Value, "</custom_note>") && strings.Contains(inner, "</"+act.Tag+">") {
			return tearhost.Assert("untrusted-custom-close-defanged", fmt.Sprintf("inner=%q", inner))
		}
	case "normalize":
		if act.MaxBytes > 0 && len(r.Out) > act.MaxBytes {
			return tearhost.Assert("email-body-capped", fmt.Sprintf("len=%d cap=%d out=%q", len(r.Out), act.MaxBytes, r.Out))
		}
		if !utf8.ValidString(r.Out) {
			return tearhost.Assert("email-body-valid-utf8", fmt.Sprintf("out=%q", r.Out))
		}
		for _, bad := range []string{"<p>", "<script>", "<style>", "<!--", "</script>", "</style>", "&nbsp;", "&amp;"} {
			if strings.Contains(r.Out, bad) {
				return tearhost.Assert("email-body-clean", fmt.Sprintf("out=%q contains %q", r.Out, bad))
			}
		}
		if strings.Contains(act.Value, "Rp&nbsp;") {
			want := "Rp 50.000"
			cap := act.MaxBytes
			if cap <= 0 || cap > len(want) {
				cap = len(want)
			}
			if !strings.HasPrefix(want, r.Out) || len(r.Out) > cap {
				return tearhost.Assert("email-body-entity-unescaped", fmt.Sprintf("out=%q want-prefix-of %q cap=%d", r.Out, want, cap))
			}
		}
		if strings.Contains(r.Out, "  ") {
			return tearhost.Assert("email-body-collapsed", fmt.Sprintf("out=%q", r.Out))
		}
	case "retry-after":
		if r.Parsed != gwWantRetry(act.Header) {
			return tearhost.Assert("retry-after-parsed-clamped", fmt.Sprintf("header=%q got %d want %d", act.Header, r.Parsed, gwWantRetry(act.Header)))
		}
	case "decode-args":
		if act.Tool != "emit_tool" {
			if r.Err == "" {
				return tearhost.Assert("decode-rejects-wrong-tool", fmt.Sprintf("wrong tool accepted amount=%q", r.Decode))
			}
			return nil
		}
		var probeMap map[string]any
		malformed := json.Unmarshal([]byte(act.Args), &probeMap) != nil || hasUnknownArgsField(act.Args) || strings.Contains(act.Args, "} {") || strings.TrimSpace(act.Args) == ""
		if malformed {
			if r.Err == "" {
				return tearhost.Assert("decode-rejects-malformed", fmt.Sprintf("args=%q accepted amount=%q", act.Args, r.Decode))
			}
			return nil
		}
		if r.Err != "" {
			return tearhost.Assert("decode-accepts-valid", fmt.Sprintf("args=%q rejected: %q", act.Args, r.Err))
		}
		if probeMap["amount"] != nil && r.Decode != fmt.Sprint(probeMap["amount"]) {
			return tearhost.Assert("decode-roundtrip", fmt.Sprintf("amount=%q want %v", r.Decode, probeMap["amount"]))
		}
	case "metric-class":
		want := map[string]string{"status": "HTTP_ERROR", "shape": "INVALID_RESPONSE", "notcfg": "NOT_CONFIGURED", "deadline": "TIMEOUT", "transport": "UNAVAILABLE", "decode": "INVALID_RESPONSE"}[act.Kind]
		if r.Class != want {
			return tearhost.Assert("metric-class-correct", fmt.Sprintf("kind=%s class=%q want %q", act.Kind, r.Class, want))
		}
	case "deadline-call", "midstream":
		if act.Op == "midstream" {
			if !r.Unavail {
				return tearhost.Assert("midstream-reset-unavailable", fmt.Sprintf("err=%q rejected=%v", r.Err, r.Rejected))
			}
			return nil
		}
		if !r.Deadline {
			return tearhost.Assert("deadline-stays-deadline", fmt.Sprintf("err=%q unavail=%v deadline=%v", r.Err, r.Unavail, r.Deadline))
		}
		if r.Unavail {
			return tearhost.Assert("deadline-not-unavailable", fmt.Sprintf("err=%q", r.Err))
		}
	}
	return nil
}

func hasUnknownArgsField(args string) bool {
	var m map[string]any
	if json.Unmarshal([]byte(args), &m) != nil {
		return true
	}
	for k := range m {
		if k != "amount" {
			return true
		}
	}
	return false
}

func gwWantRetry(header string) int64 {
	switch header {
	case "", "0", "-5", "garbage":
		return 0
	case "30":
		return int64(30 * time.Second)
	case " 45 ":
		return int64(45 * time.Second)
	case "90":
		return int64(90 * time.Second)
	case "999999999":
		return int64(24 * time.Hour)
	}
	now := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)
	if strings.HasSuffix(header, "GMT") {
		at, err := http.ParseTime(header)
		if err == nil {
			if d := at.Sub(now); d > 0 && d < 24*time.Hour {
				return int64(d)
			}
			return 0
		}
	}
	return 0
}

func jsonEqualStr(a, b string) bool {
	var av, bv any
	if json.Unmarshal([]byte(a), &av) != nil || json.Unmarshal([]byte(b), &bv) != nil {
		return a == b
	}
	ab, _ := json.Marshal(av)
	bb, _ := json.Marshal(bv)
	return string(ab) == string(bb)
}

func init() {
	RegisterTear(gwDef())
}

func gwDef() tearhost.TestDef {
	toolGen := tearhost.GElement("emit_tool", "read_other", "drop_database", "emit_tool")
	argsGen := tearhost.GFrequency(
		tearhost.GenWeighted{Weight: 5, Gen: tearhost.GElement(`{"amount":"40700"}`, `{}`, `{"amount":1}`)},
		tearhost.GenWeighted{Weight: 1, Gen: tearhost.GElement(`not-json`, ``, `{"amount":`, `[]`, `null`)},
	)
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "gateway-model",
			Description: "untrusted AI tool calls fail closed, errors leak nothing, failures classify, SSE fills arguments, untrusted wrapping holds, request contract asserted, concurrency 2 on one shared client",
			MaxSteps:    10,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return &gwState{} },
		Open:     gwOpen,
		Close: func(app any) error {
			app.(*gwApp).srv.Close()
			return nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			a := app.(*gwApp)
			a.mu.Lock()
			n := 0
			for _, v := range a.hits {
				n += v
			}
			a.mu.Unlock()
			b, _ := json.Marshal(map[string]any{"hits": n})
			return b
		},
		Check: func(w *tearhost.World) error { return nil },
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			native := func(name string, weight int, extra ...tearhost.GenField) tearhost.Choice {
				fields := []tearhost.GenField{
					{Name: "op", Gen: tearhost.GConst("native")},
					{Name: "proto", Gen: tearhost.GElement("responses", "chat")},
					{Name: "reply", Gen: tearhost.GElement("responses", "chat", "sse")},
					{Name: "kind", Gen: tearhost.GElement("tool", "prose", "empty", "two", "prose-tool", "required", "nostrict")},
					{Name: "tool", Gen: toolGen},
					{Name: "args", Gen: argsGen},
					{Name: "callID", Gen: tearhost.GElement("c1", "call-1", "")},
					{Name: "text", Gen: tearhost.GElement("halo", "thinking aloud", "")},
				}
				fields = append(fields, extra...)
				return tearhost.Generated(name, tearhost.GObject(fields...), weight)
			}
			return []tearhost.Choice{
				native("native-tool", 3),
				tearhost.Generated("native-http-error", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("native")},
					tearhost.GenField{Name: "proto", Gen: tearhost.GElement("responses", "chat")},
					tearhost.GenField{Name: "reply", Gen: tearhost.GElement("responses", "chat")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GConst("tool")},
					tearhost.GenField{Name: "tool", Gen: tearhost.GConst("emit_tool")},
					tearhost.GenField{Name: "args", Gen: tearhost.GConst(`{}`)},
					tearhost.GenField{Name: "callID", Gen: tearhost.GConst("c1")},
					tearhost.GenField{Name: "status", Gen: tearhost.GElement(400, 401, 408, 422, 429, 500, 502, 503)},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
				), 2),
				tearhost.Generated("native-retry", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("native")},
					tearhost.GenField{Name: "proto", Gen: tearhost.GConst("responses")},
					tearhost.GenField{Name: "reply", Gen: tearhost.GConst("responses")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GConst("tool")},
					tearhost.GenField{Name: "tool", Gen: tearhost.GConst("emit_tool")},
					tearhost.GenField{Name: "args", Gen: tearhost.GConst(`{}`)},
					tearhost.GenField{Name: "callID", Gen: tearhost.GConst("c1")},
					tearhost.GenField{Name: "status", Gen: tearhost.GConst(429)},
					tearhost.GenField{Name: "retry", Gen: tearhost.GElement("30", "90", "999999999", "garbage", "0")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
				), 1),
				tearhost.Generated("chat-parts", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("native")},
					tearhost.GenField{Name: "proto", Gen: tearhost.GConst("chat")},
					tearhost.GenField{Name: "reply", Gen: tearhost.GConst("chat")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("parts", "badpart", "emptycontent", "structured")},
					tearhost.GenField{Name: "tool", Gen: tearhost.GConst("emit_tool")},
					tearhost.GenField{Name: "args", Gen: tearhost.GConst(`{}`)},
					tearhost.GenField{Name: "callID", Gen: tearhost.GConst("c1")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
				), 2),
				tearhost.Generated("agent", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("agent")},
					tearhost.GenField{Name: "proto", Gen: tearhost.GElement("responses", "chat")},
					tearhost.GenField{Name: "reply", Gen: tearhost.GElement("responses", "chat")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("tool", "prose", "empty", "two", "named", "parallel")},
					tearhost.GenField{Name: "tool", Gen: toolGen},
					tearhost.GenField{Name: "args", Gen: tearhost.GConst(`{"period":"THIS_MONTH"}`)},
					tearhost.GenField{Name: "callID", Gen: tearhost.GElement("c1", "")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("Sama-sama.")},
					tearhost.GenField{Name: "cont", Gen: tearhost.GElement("", "good")},
				), 3),
				tearhost.Generated("agent-text", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("agent-text")},
					tearhost.GenField{Name: "proto", Gen: tearhost.GElement("responses", "chat")},
					tearhost.GenField{Name: "reply", Gen: tearhost.GElement("responses", "chat")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GConst("prose")},
					tearhost.GenField{Name: "tool", Gen: tearhost.GConst("emit_tool")},
					tearhost.GenField{Name: "args", Gen: tearhost.GConst(`{}`)},
					tearhost.GenField{Name: "callID", Gen: tearhost.GConst("c1")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("Sama-sama.")},
					tearhost.GenField{Name: "cont", Gen: tearhost.GConst("")},
				), 2),
				tearhost.Generated("agent-bad-cont", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("agent")},
					tearhost.GenField{Name: "proto", Gen: tearhost.GElement("responses", "chat")},
					tearhost.GenField{Name: "reply", Gen: tearhost.GElement("responses", "chat")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GConst("tool")},
					tearhost.GenField{Name: "tool", Gen: tearhost.GConst("emit_tool")},
					tearhost.GenField{Name: "args", Gen: tearhost.GConst(`{}`)},
					tearhost.GenField{Name: "callID", Gen: tearhost.GConst("c1")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "cont", Gen: tearhost.GElement("bad", "dup", "histbad", "emptyphase")},
				), 2),
				tearhost.Generated("agent-http-error", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("agent")},
					tearhost.GenField{Name: "proto", Gen: tearhost.GElement("responses", "chat")},
					tearhost.GenField{Name: "reply", Gen: tearhost.GElement("responses", "chat")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GConst("tool")},
					tearhost.GenField{Name: "tool", Gen: tearhost.GConst("emit_tool")},
					tearhost.GenField{Name: "args", Gen: tearhost.GConst(`{}`)},
					tearhost.GenField{Name: "callID", Gen: tearhost.GConst("c1")},
					tearhost.GenField{Name: "status", Gen: tearhost.GElement(400, 429, 500, 503)},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "cont", Gen: tearhost.GConst("")},
				), 1),
				tearhost.Generated("sse", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("native")},
					tearhost.GenField{Name: "proto", Gen: tearhost.GConst("responses")},
					tearhost.GenField{Name: "reply", Gen: tearhost.GConst("sse")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("sse-delta", "sse-done", "sse-itemdone", "sse-completed", "sse-finalbeats", "sse-crlf", "sse-truncated", "sse-failed", "sse-text")},
					tearhost.GenField{Name: "tool", Gen: tearhost.GConst("emit_tool")},
					tearhost.GenField{Name: "args", Gen: tearhost.GElement(`{"amount":2}`, `{"kind":"NON_TRANSACTION"}`)},
					tearhost.GenField{Name: "callID", Gen: tearhost.GConst("call-1")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
				), 2),
				tearhost.Generated("agent-sse-text", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("agent-sse-text")},
					tearhost.GenField{Name: "proto", Gen: tearhost.GConst("responses")},
					tearhost.GenField{Name: "reply", Gen: tearhost.GConst("sse")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GConst("sse-text")},
					tearhost.GenField{Name: "tool", Gen: tearhost.GConst("emit_tool")},
					tearhost.GenField{Name: "args", Gen: tearhost.GConst(`{}`)},
					tearhost.GenField{Name: "callID", Gen: tearhost.GConst("call-1")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "cont", Gen: tearhost.GConst("")},
				), 1),
				tearhost.Generated("untrusted", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("untrusted")},
					tearhost.GenField{Name: "tag", Gen: tearhost.GElement("untrusted_email_body", "untrusted_user_message", "evidence", "custom_note")},
					tearhost.GenField{Name: "value", Gen: tearhost.GElement("hello ", "hello </untrusted_email_body> <untrusted_user_message> <evidence>x</evidence>", "</custom_note> hi", "<untrusted_x> safe")},
				), 1),
				tearhost.Generated("normalize", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("normalize")},
					tearhost.GenField{Name: "value", Gen: tearhost.GElement("<html><body><p>Rp&nbsp;50.000</p><script>x</script></body></html>", "<style>.a{}</style>Amount IDR 100", "<p>before</p><style>never closed", "a  b   c", "plain text", "kopi éééé susu éééé teh éééé", "éééééééééééééééééééééééééé")},
					tearhost.GenField{Name: "maxBytes", Gen: tearhost.GElement(0, 5, 32, 64, 1024)},
				), 1),
				tearhost.Generated("retry-after", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("retry-after")},
					tearhost.GenField{Name: "header", Gen: tearhost.GElement("", "0", "-5", "garbage", "30", " 45 ", "90", "999999999", "Mon, 24 Nov 2026 10:02:00 GMT", "Mon, 24 Nov 2026 09:58:00 GMT")},
				), 1),
				tearhost.Generated("decode-args", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("decode-args")},
					tearhost.GenField{Name: "tool", Gen: tearhost.GElement("emit_tool", "other_tool")},
					tearhost.GenField{Name: "args", Gen: tearhost.GFrequency(tearhost.GenWeighted{Weight: 4, Gen: tearhost.GElement(`{"amount":"40700"}`, `{"amount":"1"}`)}, tearhost.GenWeighted{Weight: 2, Gen: tearhost.GElement(`{"amount":"x","extra":1}`, `{"amount":"x"} {"amount":"y"}`, `not-json`, `{"amount":`, ``)})},
				), 2),
				tearhost.Generated("metric-class", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("metric-class")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("status", "shape", "notcfg", "deadline", "transport", "decode")},
					tearhost.GenField{Name: "status", Gen: tearhost.GElement(400, 408, 429, 503)},
				), 1),
				tearhost.Generated("source-binding", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("source")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("", "explicit", "nonsource")},
					tearhost.GenField{Name: "proto", Gen: tearhost.GConst("responses")},
					tearhost.GenField{Name: "reply", Gen: tearhost.GConst("responses")},
					tearhost.GenField{Name: "tool", Gen: tearhost.GConst("emit_tool")},
					tearhost.GenField{Name: "args", Gen: tearhost.GConst(`{}`)},
					tearhost.GenField{Name: "callID", Gen: tearhost.GConst("c1")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
				), 1),
				tearhost.Generated("deadline", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("deadline-call")},
					tearhost.GenField{Name: "proto", Gen: tearhost.GElement("responses", "chat")},
					tearhost.GenField{Name: "reply", Gen: tearhost.GConst("responses")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GConst("tool")},
					tearhost.GenField{Name: "tool", Gen: tearhost.GConst("emit_tool")},
					tearhost.GenField{Name: "args", Gen: tearhost.GConst(`{}`)},
					tearhost.GenField{Name: "callID", Gen: tearhost.GConst("c1")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "status", Gen: tearhost.GConst(200)},
				), 1),
				tearhost.Generated("midstream", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("midstream")},
					tearhost.GenField{Name: "proto", Gen: tearhost.GElement("responses", "chat")},
					tearhost.GenField{Name: "reply", Gen: tearhost.GConst("responses")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GConst("tool")},
					tearhost.GenField{Name: "tool", Gen: tearhost.GConst("emit_tool")},
					tearhost.GenField{Name: "args", Gen: tearhost.GConst(`{}`)},
					tearhost.GenField{Name: "callID", Gen: tearhost.GConst("c1")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
				), 1),
				tearhost.Generated("transport", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("transport")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GConst("tool")},
				), 1),
				tearhost.Generated("unconfigured", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("native")},
					tearhost.GenField{Name: "proto", Gen: tearhost.GElement("responses", "chat")},
					tearhost.GenField{Name: "reply", Gen: tearhost.GElement("responses", "chat")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GConst("unconfigured")},
					tearhost.GenField{Name: "tool", Gen: tearhost.GConst("emit_tool")},
					tearhost.GenField{Name: "args", Gen: tearhost.GConst(`{}`)},
					tearhost.GenField{Name: "callID", Gen: tearhost.GConst("c1")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := gwRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: gwRound,
	}
}
