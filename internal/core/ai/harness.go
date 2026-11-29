package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/sindinyellow/sealo/internal/model"
)

// ToolCall represents an OpenAI / DeepSeek compatible function tool call returned by an LLM.
type ToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// ChatMessage represents a single turn in an OpenAI / DeepSeek /chat/completions conversation.
type ChatMessage struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Name       string     `json:"name,omitempty"`
}

// ToolSpec defines a JSON-Schema tool compatible with both LLM Function Calling and future MCP export.
type ToolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
	Handler     func(ctx context.Context, rawArgs json.RawMessage) (string, error) `json:"-"`
}

// ToolTrace records a single tool execution inside an agent run for UI inspection and append-only audit logs.
type ToolTrace struct {
	Tool          string `json:"tool"`
	Args          string `json:"args,omitempty"`
	ResultSummary string `json:"result_summary,omitempty"`
	Error         string `json:"error,omitempty"`
	DurationMs    int64  `json:"duration_ms"`
}

// RunRequest configures a profile-isolated Agent Harness loop.
type RunRequest struct {
	SessionKey   string
	Profile      string
	EntryChannel string
	ActorUserID  *uint
	ContactID    *uint
	SystemPrompt string
	History      []ChatMessage
	UserInput    string
	Tools        []ToolSpec
	MaxSteps     int
	Temperature  float64
}

// RunResult contains the final agent response and tool execution traces.
type RunResult struct {
	Content    string
	ToolTraces []ToolTrace
	Status     string
	DurationMs int64
}

// RunAgentLoop executes an OpenAI / DeepSeek compatible multi-step tool-calling loop with profile isolation
// and records an append-only AIRunLog entry.
func RunAgentLoop(ctx context.Context, db *gorm.DB, cfg Config, req RunRequest) (*RunResult, error) {
	startedAt := time.Now()
	messages := make([]ChatMessage, 0, 2+len(req.History))
	if strings.TrimSpace(req.SystemPrompt) != "" {
		messages = append(messages, ChatMessage{Role: "system", Content: req.SystemPrompt})
	}
	messages = append(messages, req.History...)
	if strings.TrimSpace(req.UserInput) != "" {
		messages = append(messages, ChatMessage{Role: "user", Content: req.UserInput})
	}
	userPromptSnapshot := buildAgentUserPromptSnapshot(req.History, req.UserInput)

	finalContent, traces, err := executeCompletionLoop(ctx, cfg, req.Profile, messages, req.Tools, req.MaxSteps, req.Temperature)
	elapsed := time.Since(startedAt).Milliseconds()
	if err != nil {
		RecordRunLog(db, model.AIRunLog{
			SessionKey:    req.SessionKey,
			Profile:       req.Profile,
			EntryChannel:  req.EntryChannel,
			ActorUserID:   req.ActorUserID,
			ContactID:     req.ContactID,
			ModelName:     cfg.Model,
			InputSummary:  truncateRunes(req.UserInput, 800),
			SystemPrompt:  req.SystemPrompt,
			UserPrompt:    userPromptSnapshot,
			ToolCallsJSON: marshalTraces(traces),
			OutputSummary: truncateRunes(err.Error(), 800),
			Status:        "error",
			DurationMs:    elapsed,
		})
		return nil, err
	}

	finalStatus := "ok"
	RecordRunLog(db, model.AIRunLog{
		SessionKey:    req.SessionKey,
		Profile:       req.Profile,
		EntryChannel:  req.EntryChannel,
		ActorUserID:   req.ActorUserID,
		ContactID:     req.ContactID,
		ModelName:     cfg.Model,
		InputSummary:  truncateRunes(req.UserInput, 800),
		SystemPrompt:  req.SystemPrompt,
		UserPrompt:    userPromptSnapshot,
		ToolCallsJSON: marshalTraces(traces),
		OutputSummary: truncateRunes(finalContent, 800),
		Status:        finalStatus,
		DurationMs:    elapsed,
	})

	return &RunResult{
		Content:    finalContent,
		ToolTraces: traces,
		Status:     finalStatus,
		DurationMs: elapsed,
	}, nil
}

// executeCompletionLoop runs a multi-step LLM + tool-calling loop without writing AIRunLog.
func executeCompletionLoop(
	ctx context.Context,
	cfg Config,
	profile string,
	initialMessages []ChatMessage,
	tools []ToolSpec,
	maxSteps int,
	temperature float64,
) (string, []ToolTrace, error) {
	if maxSteps <= 0 {
		maxSteps = 5
	} else if maxSteps > 8 {
		maxSteps = 8
	}
	temp := temperature
	if temp < 0 {
		temp = 0.2
	}

	toolMap := make(map[string]ToolSpec, len(tools))
	for _, t := range tools {
		if strings.TrimSpace(t.Name) != "" && t.Handler != nil {
			toolMap[t.Name] = t
		}
	}

	messages := make([]ChatMessage, len(initialMessages))
	copy(messages, initialMessages)

	traces := make([]ToolTrace, 0)
	var finalContent string

	for step := 0; step < maxSteps; step++ {
		toolsForStep := tools
		if step == maxSteps-1 && len(tools) > 0 {
			// On the final allowed step, encourage a conclusive natural-language summary if tools were already used.
			if len(traces) > 0 {
				toolsForStep = nil
			}
		}

		msg, err := callChatCompletionFull(ctx, cfg, messages, toolsForStep, temp)
		if err != nil {
			return "", traces, err
		}

		if len(msg.ToolCalls) == 0 {
			finalContent = strings.TrimSpace(msg.Content)
			break
		}

		messages = append(messages, ChatMessage{
			Role:      "assistant",
			Content:   msg.Content,
			ToolCalls: msg.ToolCalls,
		})

		for _, tc := range msg.ToolCalls {
			toolStarted := time.Now()
			toolName := strings.TrimSpace(tc.Function.Name)
			spec, ok := toolMap[toolName]
			var toolOutput string
			var toolErr string

			if !ok {
				toolErr = fmt.Sprintf("tool %q is not permitted in profile %q", toolName, profile)
				toolOutput = fmt.Sprintf(`{"error": %q}`, toolErr)
			} else {
				res, execErr := spec.Handler(ctx, json.RawMessage(tc.Function.Arguments))
				if execErr != nil {
					toolErr = execErr.Error()
					toolOutput = fmt.Sprintf(`{"error": %q}`, toolErr)
				} else {
					toolOutput = res
				}
			}

			traces = append(traces, ToolTrace{
				Tool:          toolName,
				Args:          truncateRunes(strings.TrimSpace(tc.Function.Arguments), 320),
				ResultSummary: truncateRunes(strings.TrimSpace(toolOutput), 400),
				Error:         truncateRunes(toolErr, 240),
				DurationMs:    time.Since(toolStarted).Milliseconds(),
			})

			messages = append(messages, ChatMessage{
				Role:       "tool",
				ToolCallID: tc.ID,
				Name:       toolName,
				Content:    toolOutput,
			})
		}
	}

	if finalContent == "" && len(traces) > 0 {
		if msg, err := callChatCompletionFull(ctx, cfg, messages, nil, temp); err == nil {
			finalContent = strings.TrimSpace(msg.Content)
		}
	}

	return finalContent, traces, nil
}

func buildAgentUserPromptSnapshot(history []ChatMessage, userInput string) string {
	var b strings.Builder
	for _, h := range history {
		content := strings.TrimSpace(h.Content)
		if content == "" {
			continue
		}
		b.WriteString(fmt.Sprintf("[%s]: %s\n", strings.TrimSpace(h.Role), content))
	}
	cleanInput := strings.TrimSpace(userInput)
	if b.Len() == 0 {
		return cleanInput
	}
	if cleanInput != "" {
		b.WriteString(fmt.Sprintf("[user]: %s", cleanInput))
	}
	return strings.TrimSpace(b.String())
}

func callChatCompletionFull(ctx context.Context, cfg Config, messages []ChatMessage, tools []ToolSpec, temperature float64) (*ChatMessage, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/") + "/chat/completions"

	bodyMap := map[string]any{
		"model":       cfg.Model,
		"temperature": temperature,
		"messages":    messages,
	}
	if len(tools) > 0 {
		toolDefs := make([]map[string]any, 0, len(tools))
		for _, t := range tools {
			params := t.Parameters
			if params == nil {
				params = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			toolDefs = append(toolDefs, map[string]any{
				"type": "function",
				"function": map[string]any{
					"name":        t.Name,
					"description": t.Description,
					"parameters":  params,
				},
			})
		}
		bodyMap["tools"] = toolDefs
		bodyMap["tool_choice"] = "auto"
	}

	reqBody, err := json.Marshal(bodyMap)
	if err != nil {
		return nil, err
	}

	cctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(cctx, http.MethodPost, endpoint, bytes.NewReader(reqBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.APIKey))

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(raw))
	}

	var parsed struct {
		Choices []struct {
			Message ChatMessage `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Choices) == 0 {
		return nil, fmt.Errorf("invalid completion response")
	}
	return &parsed.Choices[0].Message, nil
}

// RecordRunLog appends an immutable AI run audit record to ai_run_logs.
func RecordRunLog(db *gorm.DB, entry model.AIRunLog) {
	if db == nil {
		return
	}
	if strings.TrimSpace(entry.SessionKey) == "" {
		entry.SessionKey = "default"
	}
	if strings.TrimSpace(entry.Profile) == "" {
		entry.Profile = model.AIProfileInternalCopilot
	}
	if strings.TrimSpace(entry.EntryChannel) == "" {
		entry.EntryChannel = model.AIEntryWorkbench
	}
	if strings.TrimSpace(entry.Status) == "" {
		entry.Status = "ok"
	}
	entry.InputSummary = truncateRunes(entry.InputSummary, 1000)
	entry.SystemPrompt = truncateRunes(entry.SystemPrompt, 32000)
	entry.UserPrompt = truncateRunes(entry.UserPrompt, 32000)
	entry.OutputSummary = truncateRunes(entry.OutputSummary, 1000)
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now()
	}
	_ = db.Create(&entry).Error
}

func marshalTraces(traces []ToolTrace) string {
	if len(traces) == 0 {
		return ""
	}
	b, err := json.Marshal(traces)
	if err != nil {
		return ""
	}
	return string(b)
}

func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	r := []rune(strings.TrimSpace(s))
	if len(r) <= max {
		return string(r)
	}
	return string(r[:max]) + "..."
}
