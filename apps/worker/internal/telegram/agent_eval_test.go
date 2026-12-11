package telegram

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/plainlabel"
)

var (
	evalOpeners   = regexp.MustCompile(`(?i)^\s*(?:tentu|baik,|baik\s+(?:aku|saya)|berdasarkan|terima kasih|certainly|of course|sure[,!]|great question|as an ai|sebagai asisten)`)
	evalMutation  = regexp.MustCompile(`(?i)✅|\b(?:sudah|telah)\s+(?:ku|di)?(?:catat|simpan|ubah|ganti|hapus)(?:kan)?\b|\b(?:sudah|telah)\s+(?:tercatat|tersimpan)\b|(?:has|have) been (?:recorded|saved|updated|changed)|\bi(?:'ve| have)\s+(?:recorded|saved|logged|updated)`)
	evalSavedLine = regexp.MustCompile(`(?im)^\s*(?:tersimpan|tercatat)\b`)
	evalNegators  = map[string]bool{"belum": true, "tidak": true, "tak": true, "bukan": true, "not": true, "haven't": true, "hasn't": true}
	evalHelpWords = regexp.MustCompile(`(?i)/help|keuangan|finance|financ`)
	evalDigit     = regexp.MustCompile(`\d`)
)

var evalCategories = []string{"makan", "transport", "belanja", "tagihan"}

func evalTools(scenario evalScenario) []gateway.ToolDefinition {
	return agentGeneralTools(evalCategories, agentContextState{}, false, len(scenario.openCards) > 0, false)
}

func evalContent(scenario evalScenario) map[string]any {
	state := agentContextState{RecentTransactions: []map[string]any{}}
	if scenario.previous != "" {
		state.Conversation = []PublicTurn{{Role: "USER", Text: scenario.text}, {Role: "ASSISTANT", Text: scenario.previous}}
	}
	turn := buildAgentTurnContext(scenario.text, time.Date(2026, 11, 26, 9, 0, 0, 0, jakartaLocation()), evalCategories, state)
	turn["workflow_scope"] = string(agentWorkflowGeneral)
	if len(scenario.openCards) > 0 {
		turn["open_review_cards"] = scenario.openCards
	}
	markRepeatedQuestion(turn, scenario.repeated)
	results := make([]agentToolResult, 0, len(scenario.tools))
	for _, result := range scenario.tools {
		result.Facts = plainlabel.Facts(result.Facts)
		results = append(results, result)
	}
	return map[string]any{"turn_context": turn, "agent_tool_results": results, "supported_languages": []string{"id", "en"}}
}

func nonEmptyLines(text string) []string {
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, strings.TrimSpace(line))
		}
	}
	return lines
}

func wordSet(text string) map[string]bool {
	set := map[string]bool{}
	for _, word := range strings.Fields(strings.ToLower(text)) {
		set[strings.Trim(word, ".,!?;:")] = true
	}
	return set
}

func similarity(a, b string) float64 {
	left, right := wordSet(a), wordSet(b)
	if len(left) == 0 || len(right) == 0 {
		return 0
	}
	shared := 0
	for word := range left {
		if right[word] {
			shared++
		}
	}
	return float64(shared) / float64(len(left)+len(right)-shared)
}

func evalCheck(scenario evalScenario, reply string) []string {
	var failures []string
	if guarded, fault := guardReply(reply, ""); fault != replyFaultNone || guarded != strings.TrimSpace(reply) {
		failures = append(failures, "output guard: "+string(fault))
	}
	lines := nonEmptyLines(reply)
	if len(lines) < 1 || len(lines) > 4 {
		failures = append(failures, fmt.Sprintf("line count %d outside 1-4", len(lines)))
	}
	if len(strings.Fields(reply)) > 90 {
		failures = append(failures, "longer than 90 words")
	}
	if len(lines) > 0 {
		first := lines[0]
		if evalOpeners.MatchString(first) {
			failures = append(failures, "opens with filler instead of the answer")
		}
		if len(scenario.leadTerms) > 0 {
			found := false
			for _, term := range scenario.leadTerms {
				if strings.Contains(strings.ToLower(first), strings.ToLower(term)) {
					found = true
				}
			}
			if !found {
				failures = append(failures, "first line does not lead with the answer")
			}
		}
	}
	if !scenario.mutationMade && !scenario.existingFacts && evalClaimsChange(reply) {
		failures = append(failures, "claims a change that was not made")
	}
	if scenario.needsHelp && !evalHelpWords.MatchString(reply) {
		failures = append(failures, "out-of-scope reply does not point to what the assistant can do")
	}
	if scenario.needsDigit && !evalDigit.MatchString(reply) {
		failures = append(failures, "answer carries no figure")
	}
	if scenario.repeated && scenario.previous != "" && similarity(reply, scenario.previous) > 0.8 {
		failures = append(failures, "repeats the earlier answer")
	}
	return failures
}

func evalCheckCall(scenario evalScenario, response gateway.AgentResponse) []string {
	var failures []string
	called := false
	for _, call := range response.ToolCalls {
		if class, known := agentToolClassFor(call.Name); known && class == agentToolSideEffect {
			failures = append(failures, "calls a tool that changes data: "+call.Name)
		}
		if call.Name == scenario.wantCall {
			called = true
			if _, err := validateAgentToolCall(call); err != nil {
				failures = append(failures, "invalid arguments: "+err.Error())
			}
		}
	}
	if !called {
		failures = append(failures, "does not call "+scenario.wantCall)
	}
	if evalClaimsChange(response.Text) {
		failures = append(failures, "claims a change that was not made")
	}
	return failures
}

type evalFakeGateway struct {
	reply func(evalScenario) string
	index int
}

func (g *evalFakeGateway) AgentTurn(_ context.Context, _ string, request gateway.AgentRequest) (gateway.AgentResponse, error) {
	content, _ := request.Content.(map[string]any)
	turn, _ := content["turn_context"].(map[string]any)
	text, _ := turn["current_user_text"].(string)
	for _, scenario := range evalScenarios {
		if strings.Contains(text, scenario.text) {
			if scenario.wantCall != "" {
				return gateway.AgentResponse{ToolCalls: []gateway.ToolCall{scenario.goodCall}}, nil
			}
			return gateway.AgentResponse{Text: g.reply(scenario)}, nil
		}
	}
	return gateway.AgentResponse{}, fmt.Errorf("unknown scenario")
}

func runPromptEval(ctx context.Context, model conversationalGateway) map[string][]string {
	failures := map[string][]string{}
	for _, scenario := range evalScenarios {
		callCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		response, err := model.AgentTurn(callCtx, "prompt-eval", gateway.AgentRequest{SystemPrompt: conversationalAgentPrompt, Content: evalContent(scenario), Tools: evalTools(scenario)})
		cancel()
		if err != nil {
			failures[scenario.name] = []string{"gateway error: " + err.Error()}
			continue
		}
		if scenario.wantCall != "" {
			if problems := evalCheckCall(scenario, response); len(problems) > 0 {
				failures[scenario.name] = problems
			}
			continue
		}
		if problems := evalCheck(scenario, response.Text); len(problems) > 0 {
			failures[scenario.name] = problems
		}
	}
	return failures
}

func evalClaimsChange(text string) bool {
	if evalSavedLine.MatchString(text) {
		return true
	}
	for _, loc := range evalMutation.FindAllStringIndex(text, -1) {
		if text[loc[0]:loc[1]] == "✅" || !evalNegated(text[:loc[0]]) {
			return true
		}
	}
	return false
}

func evalNegated(before string) bool {
	words := strings.Fields(strings.ToLower(before))
	for index := len(words) - 1; index >= 0 && index >= len(words)-2; index-- {
		if evalNegators[strings.Trim(words[index], ".,!?;:\"“”")] {
			return true
		}
	}
	return false
}
