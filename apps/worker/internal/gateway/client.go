package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
)

type Client struct {
	baseURL  string
	apiKey   string
	model    string
	protocol string
	http     *http.Client
	task     string
	purpose  string
	record   Recorder
}

type Metadata struct {
	Model              string
	InputTokens        int
	OutputTokens       int
	Cost               string
	CallKind           string
	ToolName           string
	SourceEventID      string
	Capability         string
	Purpose            string
	PolicyVersion      string
	Dimensions         []string
	AnsweredDimensions []string
	ResidualDimensions []string
}

type CallMetric struct {
	Task               string
	Protocol           string
	Model              string
	Status             string
	ErrorClass         string
	DurationMs         int64
	InputTokens        int
	OutputTokens       int
	Cost               string
	CallKind           string
	ToolName           string
	SourceEventID      string
	Capability         string
	Purpose            string
	PolicyVersion      string
	Dimensions         []string
	AnsweredDimensions []string
	ResidualDimensions []string
	AcceptedDimensions []string
}

type Recorder func(context.Context, CallMetric)

type sourceEventContextKey struct{}
type phaseContextKey struct{}

type phaseMetadata struct{ purpose, policyVersion string }

func withSourceEvent(ctx context.Context, sourceEventID string) context.Context {
	return context.WithValue(ctx, sourceEventContextKey{}, sourceEventID)
}

func WithSourceEvent(ctx context.Context, sourceEventID string) context.Context {
	return withSourceEvent(ctx, sourceEventID)
}

type nonSourceContextKey struct{}

func WithNonSourceRequest(ctx context.Context) context.Context {
	return context.WithValue(withSourceEvent(ctx, ""), nonSourceContextKey{}, true)
}

func ensureSourceEvent(ctx context.Context, requestID string) context.Context {
	if sourceEventFrom(ctx) != "" {
		return ctx
	}
	if nonSource, _ := ctx.Value(nonSourceContextKey{}).(bool); nonSource {
		return ctx
	}
	return withSourceEvent(ctx, requestID)
}

func sourceEventFrom(ctx context.Context) string {
	sourceEventID, _ := ctx.Value(sourceEventContextKey{}).(string)
	return sourceEventID
}

func WithPhaseMetadata(ctx context.Context, purpose, policyVersion string) context.Context {
	return context.WithValue(ctx, phaseContextKey{}, phaseMetadata{purpose, policyVersion})
}

type ToolDefinition struct {
	Name        string
	Description string
	Parameters  map[string]any
}

type NativeToolOptions struct {
	Required        bool
	ReasoningEffort string
	DisableStrict   bool
}

type ToolCall struct {
	ResponseID string
	CallID     string
	Name       string
	Arguments  json.RawMessage
}

func (c *Client) NativeToolCall(ctx context.Context, requestID, systemPrompt string, content any, tools []ToolDefinition, optionValues ...NativeToolOptions) (call ToolCall, metadata Metadata, err error) {
	ctx = ensureSourceEvent(ctx, requestID)
	started := time.Now()
	defer func() {
		metadata.Dimensions = semanticDimensions(call.Arguments)
		metadata.AnsweredDimensions = metadata.Dimensions
		c.observe(ctx, started, metadata, err)
	}()
	call, metadata, err = c.nativeToolCall(ctx, requestID, systemPrompt, content, tools, optionValues...)
	return
}

func DecodeToolArguments[T any](call ToolCall, expectedName string) (T, error) {
	var out T
	if call.Name != expectedName {
		return out, fmt.Errorf("unexpected native tool %q", call.Name)
	}
	decoder := json.NewDecoder(bytes.NewReader(call.Arguments))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&out); err != nil {
		return out, fmt.Errorf("decode %s arguments: %w", expectedName, err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return out, fmt.Errorf("decode %s arguments: trailing JSON", expectedName)
	}
	return out, nil
}

func (c *Client) nativeToolCall(ctx context.Context, requestID, systemPrompt string, content any, tools []ToolDefinition, optionValues ...NativeToolOptions) (ToolCall, Metadata, error) {
	if c.baseURL == "" || c.apiKey == "" || c.model == "" {
		return ToolCall{}, Metadata{}, ErrNotConfigured
	}
	userContent, err := normalizeContent(content)
	if err != nil {
		return ToolCall{}, Metadata{}, err
	}
	options := NativeToolOptions{}
	if len(optionValues) > 0 {
		options = optionValues[0]
	}
	encodedTools := make([]map[string]any, 0, len(tools))
	allowed := make(map[string]bool, len(tools))
	for _, tool := range tools {
		encoded := map[string]any{"type": "function", "name": tool.Name, "description": tool.Description, "parameters": tool.Parameters}
		if !options.DisableStrict {
			encoded["strict"] = true
		}
		encodedTools = append(encodedTools, encoded)
		allowed[tool.Name] = true
	}
	toolChoice := any("auto")
	if options.Required {
		toolChoice = "required"
	}
	payload := map[string]any{"model": c.model, "input": []map[string]any{{"role": "system", "content": systemPrompt}, {"role": "user", "content": userContent}}, "tools": encodedTools, "tool_choice": toolChoice, "stream": true}
	if options.ReasoningEffort != "" {
		payload["reasoning_effort"] = options.ReasoningEffort
	}
	payload["parallel_tool_calls"] = false
	body, err := json.Marshal(payload)
	if err != nil {
		return ToolCall{}, Metadata{}, fmt.Errorf("encode tool request: %w", err)
	}
	if c.protocol == "chat_completions" {
		return c.nativeChatCompletion(ctx, requestID, systemPrompt, userContent, encodedTools, options)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/responses", bytes.NewReader(body))
	if err != nil {
		return ToolCall{}, Metadata{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-ID", requestID)
	resp, err := c.http.Do(req)
	if err != nil {
		return ToolCall{}, Metadata{}, transportError(ctx, "call LLM tool gateway", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ToolCall{}, Metadata{}, statusFailure(resp, "responses")
	}
	raw, err := readBounded(ctx, resp.Body)
	if err != nil {
		return ToolCall{}, Metadata{}, err
	}
	result, err := decodeResponses(raw)
	if err != nil {
		return ToolCall{}, Metadata{}, err
	}
	call, metadata, err := validateNativeCalls(result.Calls, allowed, options, result.Metadata)
	metadata.CallKind = "NATIVE_TOOL"
	metadata.ToolName = call.Name
	return call, metadata, err
}

func normalizeToolArguments(raw json.RawMessage) json.RawMessage {
	var encoded string
	if json.Unmarshal(raw, &encoded) == nil {
		return json.RawMessage(encoded)
	}
	return raw
}

func (c *Client) nativeChatCompletion(ctx context.Context, requestID, systemPrompt string, userContent any, tools []map[string]any, options NativeToolOptions) (ToolCall, Metadata, error) {
	var err error
	userContent, err = chatContent(userContent)
	if err != nil {
		return ToolCall{}, Metadata{}, err
	}
	functions := make([]map[string]any, 0, len(tools))
	for _, tool := range tools {
		functions = append(functions, chatFunction(tool))
	}
	choice := any("auto")
	if options.Required {
		choice = "required"
	}
	payload := map[string]any{"model": c.model, "messages": chatMessages(systemPrompt, userContent), "tools": functions, "tool_choice": choice, "stream": false}
	if options.ReasoningEffort != "" {
		payload["reasoning_effort"] = options.ReasoningEffort
	}
	payload["parallel_tool_calls"] = false
	return c.doChatToolCall(ctx, requestID, payload, options)
}

func chatFunction(tool map[string]any) map[string]any {
	definition := map[string]any{"name": tool["name"], "description": tool["description"], "parameters": tool["parameters"]}
	if strict, ok := tool["strict"]; ok {
		definition["strict"] = strict
	}
	return map[string]any{"type": "function", "function": definition}
}

func chatMessages(systemPrompt string, userContent any) []map[string]any {
	if chatContentEmpty(userContent) {
		userContent = "Use the required tool call to answer for the supplied evidence."
	}
	return []map[string]any{{"role": "system", "content": systemPrompt}, {"role": "user", "content": userContent}}
}

func chatContent(content any) (any, error) {
	parts, ok := content.([]map[string]any)
	if !ok {
		return content, nil
	}
	converted := make([]map[string]any, 0, len(parts))
	for _, part := range parts {
		switch part["type"] {
		case "input_text":
			value, ok := part["text"].(string)
			if !ok || strings.TrimSpace(value) == "" {
				return nil, fmt.Errorf("invalid chat text part")
			}
			converted = append(converted, map[string]any{"type": "text", "text": value})
		case "input_image":
			url, ok := part["image_url"].(string)
			if !ok || url == "" {
				return nil, fmt.Errorf("invalid chat image part")
			}
			converted = append(converted, map[string]any{"type": "image_url", "image_url": map[string]any{"url": url}})
		default:
			return nil, fmt.Errorf("unsupported chat content part type %q", part["type"])
		}
	}
	return converted, nil
}

func chatContentEmpty(content any) bool {
	switch value := content.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(value) == ""
	case []map[string]any:
		return len(value) == 0
	case []any:
		return len(value) == 0
	default:
		return false
	}
}

func (c *Client) doChatToolCall(ctx context.Context, requestID string, payload map[string]any, options NativeToolOptions) (ToolCall, Metadata, error) {
	result, err := c.doChatCompletion(ctx, requestID, payload)
	if err != nil {
		return ToolCall{}, Metadata{}, err
	}
	allowed := map[string]bool{}
	for _, raw := range payload["tools"].([]map[string]any) {
		fn := raw["function"].(map[string]any)
		allowed[fn["name"].(string)] = true
	}
	call, metadata, err := validateNativeCalls(result.calls, allowed, options, result.metadata)
	metadata.CallKind = "NATIVE_TOOL"
	metadata.ToolName = call.Name
	return call, metadata, err
}

type chatCompletionResult struct {
	id       string
	text     string
	calls    []ToolCall
	metadata Metadata
}

func (c *Client) doChatCompletion(ctx context.Context, requestID string, payload map[string]any) (chatCompletionResult, error) {
	var result chatCompletionResult
	body, err := json.Marshal(payload)
	if err != nil {
		return result, fmt.Errorf("encode chat completion request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return result, err
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-ID", requestID)
	resp, err := c.http.Do(req)
	if err != nil {
		return result, transportError(ctx, "call chat completion gateway", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return result, statusFailure(resp, "chat completion")
	}
	raw, err := readBounded(ctx, resp.Body)
	if err != nil {
		return result, err
	}
	var env struct {
		ID, Model, Cost string
		Usage           struct {
			Input  int `json:"prompt_tokens"`
			Output int `json:"completion_tokens"`
		} `json:"usage"`
		Choices []struct {
			Message struct {
				Content   string `json:"content"`
				ToolCalls []struct {
					ID, Type string
					Function struct{ Name, Arguments string } `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := decodeStrict(raw, &env); err != nil {
		return result, err
	}
	result.id = env.ID
	result.metadata = Metadata{Model: env.Model, InputTokens: env.Usage.Input, OutputTokens: env.Usage.Output, Cost: env.Cost}
	for _, choice := range env.Choices {
		if strings.TrimSpace(choice.Message.Content) != "" {
			if result.text != "" {
				result.text += "\n"
			}
			result.text += strings.TrimSpace(choice.Message.Content)
		}
		for _, call := range choice.Message.ToolCalls {
			if call.Type == "function" {
				result.calls = append(result.calls, ToolCall{ResponseID: env.ID, CallID: call.ID, Name: call.Function.Name, Arguments: json.RawMessage(call.Function.Arguments)})
			}
		}
	}
	return result, nil
}

func validateNativeCalls(calls []ToolCall, allowed map[string]bool, options NativeToolOptions, metadata Metadata) (ToolCall, Metadata, error) {
	if len(calls) != 1 {
		if len(calls) == 0 {
			return ToolCall{}, metadata, ToolCallShapeError{"no native tool call"}
		}
		return ToolCall{}, metadata, ToolCallShapeError{"multiple native tool calls"}
	}
	for _, call := range calls {
		if !allowed[call.Name] {
			return ToolCall{}, metadata, ToolCallShapeError{"unknown tool"}
		}
		if len(call.Arguments) == 0 || !json.Valid(call.Arguments) {
			return ToolCall{}, metadata, ToolCallShapeError{"invalid tool arguments"}
		}
	}
	return calls[0], metadata, nil
}

func New(baseURL, apiKey, model string) *Client {
	protocol := strings.TrimSpace(os.Getenv("LLM_GATEWAY_PROTOCOL"))
	if protocol == "" {
		protocol = "responses"
	}
	return NewWithProtocol(baseURL, apiKey, model, protocol)
}

func NewWithProtocol(baseURL, apiKey, model, protocol string) *Client {
	if protocol != "responses" && protocol != "chat_completions" {
		protocol = "responses"
	}
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), apiKey: apiKey, model: model, protocol: protocol, http: &http.Client{Timeout: 60 * time.Second}}
}

func (c *Client) WithRecorder(task string, record Recorder) *Client {
	clone := *c
	clone.task = task
	clone.purpose = purposeForTask(task)
	clone.record = record
	return &clone
}

func purposeForTask(task string) string {
	switch task {
	case "TELEGRAM_NATIVE":
		return "EXTRACTION"
	case "DOCUMENT_EXTRACTION", "BANK_EXTRACTION", "FINANCIAL_EMAIL_EXTRACTION":
		return "EXTRACTION"
	case "DOCUMENT_REPAIR":
		return "DOCUMENT_REPAIR"
	default:
		return "OTHER_BOUNDED"
	}
}

var semanticFieldNames = map[string]string{
	"type": "transaction_type", "transaction_type": "transaction_type", "amount": "amount", "amount_idr": "amount",
	"transaction_at": "transaction_at", "date": "transaction_at", "pay_date": "transaction_at",
	"category": "category", "category_slug": "category", "merchant": "merchant", "merchant_raw": "merchant",
	"account": "account", "account_hint": "account", "wealth_account": "wealth_account", "purpose": "purpose",
	"payment_status": "payment_status", "employer": "employer", "net_pay": "net_pay",
}

func semanticDimensions(raw []byte) []string {
	var value any
	if len(raw) == 0 || json.Unmarshal(raw, &value) != nil {
		return nil
	}
	found := map[string]bool{}
	var visit func(any)
	visit = func(node any) {
		switch item := node.(type) {
		case map[string]any:
			for key, child := range item {
				if dimension, ok := semanticFieldNames[key]; ok {
					found[dimension] = true
				}
				visit(child)
			}
		case []any:
			for _, child := range item {
				visit(child)
			}
		}
	}
	visit(value)
	result := make([]string, 0, len(found))
	for dimension := range found {
		result = append(result, dimension)
	}
	return uniqueDimensions(result)
}

func uniqueDimensions(dimensions []string) []string {
	seen := map[string]bool{}
	result := make([]string, 0, len(dimensions))
	for _, dimension := range dimensions {
		if dimension != "" && !seen[dimension] {
			seen[dimension] = true
			result = append(result, dimension)
		}
	}
	slices.Sort(result)
	return result
}

func (c *Client) observe(ctx context.Context, started time.Time, metadata Metadata, callErr error) {
	if c.record == nil {
		return
	}
	status, errorClass := "SUCCEEDED", ""
	if callErr != nil {
		status, errorClass = "FAILED", metricErrorClass(callErr)
	}
	model := metadata.Model
	if model == "" {
		model = c.model
	}
	phase, _ := ctx.Value(phaseContextKey{}).(phaseMetadata)
	purpose := c.purpose
	if phase.purpose != "" {
		purpose = phase.purpose
	}
	metric := CallMetric{Task: c.task, Protocol: c.protocol, Model: model, Status: status, ErrorClass: errorClass, DurationMs: time.Since(started).Milliseconds(), InputTokens: metadata.InputTokens, OutputTokens: metadata.OutputTokens, Cost: metadata.Cost, CallKind: metadata.CallKind, ToolName: metadata.ToolName, Purpose: purpose, PolicyVersion: phase.policyVersion, Dimensions: metadata.Dimensions, AnsweredDimensions: metadata.AnsweredDimensions, ResidualDimensions: metadata.ResidualDimensions, Capability: "GENERATIVE"}
	metric.Capability = "GENERATIVE"
	metric.SourceEventID = sourceEventFrom(ctx)
	if metric.SourceEventID == "" {
		metric.SourceEventID = metadata.SourceEventID
	}
	if metric.Purpose == "" {
		metric.Purpose = purposeForTask(c.task)
	}
	if len(metric.Dimensions) == 0 && metadata.ToolName != "" {
		metric.Dimensions = []string{metadata.ToolName}
	}
	c.record(ctx, metric)
}

func metricErrorClass(err error) string {
	message := strings.ToLower(err.Error())
	var status *StatusError
	var unavailable *UnavailableError
	switch {
	case errors.Is(err, ErrNotConfigured):
		return "NOT_CONFIGURED"
	case errors.Is(err, ErrToolCallShape):
		return "INVALID_RESPONSE"
	case strings.Contains(message, "timeout") || strings.Contains(message, "deadline"):
		return "TIMEOUT"
	case errors.As(err, &status):
		return "HTTP_ERROR"
	case errors.As(err, &unavailable) || strings.Contains(message, "unavailable"):
		return "UNAVAILABLE"
	case strings.Contains(message, "http"):
		return "HTTP_ERROR"
	case strings.Contains(message, "decode") || strings.Contains(message, "invalid") || strings.Contains(message, "trailing json"):
		return "INVALID_RESPONSE"
	case strings.Contains(message, "not configured"):
		return "NOT_CONFIGURED"
	default:
		return "GATEWAY_ERROR"
	}
}

func readBounded(ctx context.Context, reader io.Reader) ([]byte, error) {
	limited := io.LimitReader(reader, (2<<20)+1)
	raw, err := io.ReadAll(limited)
	if err != nil {
		return nil, transportError(ctx, "read LLM response", err)
	}
	if len(raw) > 2<<20 {
		return nil, fmt.Errorf("LLM gateway response exceeds 2 MiB")
	}
	return raw, nil
}

func decodeStrict(raw []byte, out any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if err := decoder.Decode(out); err != nil {
		return fmt.Errorf("decode LLM response: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return fmt.Errorf("decode LLM response: trailing JSON")
	}
	return nil
}

func normalizeContent(content any) (any, error) {
	switch content.(type) {
	case string, []map[string]any:
		return content, nil
	default:
		encoded, err := json.Marshal(content)
		if err != nil {
			return nil, fmt.Errorf("encode LLM user content: %w", err)
		}
		return string(encoded), nil
	}
}
