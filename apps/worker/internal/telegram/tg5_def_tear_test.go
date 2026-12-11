package telegram

import (
	"encoding/json"
	"fmt"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func tg5RunCase(name string) error {
	switch name {
	case "bot-typing":
		return tg5CaseBotTyping()
	case "help-limit":
		return tg5CaseHelpLimit()
	case "set-commands-registers":
		return tg5CaseSetCommandsRegisters()
	case "set-commands-okfalse":
		return tg5CaseSetCommandsOkFalse()
	case "is-help-command":
		return tg5CaseIsHelpCommand()
	case "set-commands-no-token":
		return tg5CaseSetCommandsNoToken()
	case "copy-audit":
		return tg5CaseCopyAudit()
	case "native-v2":
		return tg5CaseNativeV2()
	case "transfer-contract":
		return tg5CaseTransferContract()
	case "ambiguous-merchant":
		return tg5CaseAmbiguousMerchant()
	case "call-parallel-reads":
		return tg5CaseCallParallelReads()
	case "call-five-reads":
		return tg5CaseCallFiveReads()
	case "call-mixed":
		return tg5CaseCallMixed()
	case "call-multi":
		return tg5CaseCallMulti()
	case "call-second":
		return tg5CaseCallSecond()
	case "call-budget":
		return tg5CaseCallBudget()
	case "call-unavailable":
		return tg5CaseCallUnavailable()
	case "finance-tools":
		return tg5CaseFinanceTools()
	case "sideeffect-executor":
		return tg5CaseSideEffectExecutor()
	case "specialized-executors":
		return tg5CaseSpecializedExecutors()
	case "mutation-fallbacks":
		return tg5CaseMutationFallbacks()
	case "final-status":
		return tg5CaseFinalStatus()
	case "refusals":
		return tg5CaseRefusals()
	case "finance-not-detail":
		return tg5CaseFinanceNotDetail()
	case "card-title-reason":
		return tg5CaseCardTitleReason()
	case "unknown-merchant-card":
		return tg5CaseUnknownMerchantCard()
	case "card-omit-buttons":
		return tg5CaseCardOmitButtons()
	case "income-card-render":
		return tg5CaseIncomeCardRender()
	case "why-line":
		return tg5CaseWhyLine()
	case "parse-reply-date":
		return tg5CaseParseReplyDate()
	case "leap-day":
		return tg5CaseLeapDay()
	case "payslip-disputed":
		return tg5CasePayslipDisputed()
	case "category-tap":
		return tg5CaseCategoryTap()
	case "category-chooser-history":
		return tg5CaseCategoryChooserHistory()
	case "ignore-kinds":
		return tg5CaseIgnoreKinds()
	case "source-transfer":
		return tg5CaseSourceTransfer()
	case "income-confirm-change":
		return tg5CaseIncomeConfirmChange()
	case "stale-tap":
		return tg5CaseStaleTap()
	case "reopened-review":
		return tg5CaseReopenedReview()
	case "multi-category-merchant":
		return tg5CaseMultiCategoryMerchant()
	case "outoforder-outcome":
		return tg5CaseOutOfOrderOutcome()
	case "duplicate-tap":
		return tg5CaseDuplicateTap()
	case "incoming-transfer":
		return tg5CaseIncomingTransfer()
	case "claimed-retirement":
		return tg5CaseClaimedRetirement()
	case "outcome-expired":
		return tg5CaseOutcomeExpired()
	case "transfer-mergeable":
		return tg5CaseTransferMergeable()
	case "one-live-card":
		return tg5CaseOneLiveCard()
	case "burst-position":
		return tg5CaseBurstPosition()
	case "position-leaves-alone":
		return tg5CasePositionLeavesAlone()
	case "other-copies":
		return tg5CaseOtherCopies()
	case "ubah-reopen":
		return tg5CaseUbahReopen()
	case "ubah-after-window":
		return tg5CaseUbahAfterWindow()
	case "ubah-expiry-job":
		return tg5CaseUbahExpiryJob()
	case "evidence-issue":
		return tg5CaseEvidenceIssue()
	case "evidence-expired":
		return tg5CaseEvidenceExpired()
	case "evidence-rejects":
		return tg5CaseEvidenceRejects()
	case "evidence-forged":
		return tg5CaseEvidenceForged()
	case "evidence-stale":
		return tg5CaseEvidenceStale()
	case "evidence-model-safe":
		return tg5CaseEvidenceModelSafe()
	case "evidence-hostile":
		return tg5CaseEvidenceHostile()
	case "evidence-collide":
		return tg5CaseEvidenceCollide()
	case "evidence-bounded":
		return tg5CaseEvidenceBounded()
	case "terminal-atomic":
		return tg5CaseTerminalAtomic()
	case "terminal-hook-fails":
		return tg5CaseTerminalHookFails()
	case "terminal-not-owned":
		return tg5CaseTerminalNotOwned()
	case "terminal-malformed":
		return tg5CaseTerminalMalformed()
	case "terminal-cause":
		return tg5CaseTerminalCause()
	case "member-auth":
		return tg5CaseMemberAuth()
	case "removed-member":
		return tg5CaseRemovedMember()
	case "merchant-only":
		return tg5CaseMerchantOnly()
	case "merchant-first":
		return tg5CaseMerchantFirst()
	case "no-judgment":
		return tg5CaseNoJudgment()
	case "assistant-never-answers":
		return tg5CaseAssistantNeverRow(0)
	case "never-1":
		return tg5CaseAssistantNeverRow(1)
	case "never-2":
		return tg5CaseAssistantNeverRow(2)
	case "never-3":
		return tg5CaseAssistantNeverRow(3)
	case "never-4":
		return tg5CaseAssistantNeverRow(4)
	case "assistant-shows-waiting":
		return tg5CaseAssistantShowsWaiting()
	case "assistant-payslip":
		return tg5CaseAssistantPayslip()
	case "merchant-learning-reply":
		return tg5CaseMerchantLearningReply()
	}
	return fmt.Errorf("unknown tg5 case %q", name)
}

func tg5AllCases() []string {
	return []string{
		"bot-typing", "help-limit", "set-commands-registers", "set-commands-okfalse", "is-help-command", "set-commands-no-token", "copy-audit", "native-v2", "transfer-contract", "ambiguous-merchant", "call-parallel-reads", "call-five-reads", "call-mixed", "call-multi", "call-second", "call-budget", "call-unavailable", "finance-tools", "sideeffect-executor", "specialized-executors", "mutation-fallbacks", "final-status", "refusals", "finance-not-detail", "card-title-reason", "unknown-merchant-card", "card-omit-buttons", "income-card-render", "why-line", "parse-reply-date", "leap-day", "payslip-disputed",
		"category-tap", "category-chooser-history", "ignore-kinds", "source-transfer", "income-confirm-change", "stale-tap", "reopened-review", "multi-category-merchant", "outoforder-outcome", "duplicate-tap", "incoming-transfer", "claimed-retirement", "outcome-expired", "transfer-mergeable",
		"one-live-card", "burst-position", "position-leaves-alone", "other-copies", "ubah-reopen", "ubah-after-window", "ubah-expiry-job",
		"evidence-issue", "evidence-expired", "evidence-rejects", "evidence-forged", "evidence-stale", "evidence-model-safe", "evidence-hostile", "evidence-collide", "evidence-bounded",
		"terminal-atomic", "terminal-hook-fails", "terminal-not-owned", "terminal-malformed", "terminal-cause",
		"member-auth", "removed-member", "merchant-only", "merchant-first", "no-judgment",
		"assistant-never-answers", "never-1", "never-2", "never-3", "never-4", "assistant-shows-waiting", "assistant-payslip", "merchant-learning-reply",
	}
}

func tg5Group(name string) []string {
	switch name {
	case "pure":
		return tg5AllCases()[:32]
	case "cards":
		return tg5AllCases()[32:46]
	case "one":
		return tg5AllCases()[46:53]
	case "evidence":
		return tg5AllCases()[53:62]
	case "terminal":
		return tg5AllCases()[62:67]
	case "member":
		return tg5AllCases()[67:72]
	case "contract":
		return tg5AllCases()[72:80]
	}
	return nil
}

func tg5ChunkCount(group string, n int) int {
	if group == "member" || group == "contract" {
		if n < 2 {
			return 1
		}
		return n
	}
	return 4
}

func tg5DefFor(id, group string) tearhost.TestDef {
	cases := tg5Group(group)
	nChunks := tg5ChunkCount(group, len(cases))
	return tearhost.TestDef{
		Info: tearhost.TestInfo{ID: id, MaxSteps: 1, Hosts: []string{"app"}},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			out := make([]tearhost.Choice, 0, len(cases)+1)
			for _, c := range cases {
				out = append(out, tearhost.Exact(map[string]any{"op": "case", "case": c}, 1))
			}
			for qi := 0; qi < nChunks; qi++ {
				out = append(out, tearhost.Exact(map[string]any{"op": "chunk", "idx": qi}, 8))
			}
			return out, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var in struct {
				Op   string `json:"op"`
				Case string `json:"case"`
				Idx  int    `json:"idx"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			if in.Op == "chunk" {
				size := (len(cases) + nChunks - 1) / nChunks
				lo := in.Idx * size
				if lo > len(cases) {
					lo = len(cases)
				}
				hi := lo + size
				if hi > len(cases) {
					hi = len(cases)
				}
				batch := cases[lo:hi]
				for _, c := range batch {
					if err := tg5RunCase(c); err != nil {
						return nil, fmt.Errorf("case %s: %w", c, err)
					}
				}
				b, _ := json.Marshal(map[string]any{"op": "chunk", "idx": in.Idx})
				w.Send("app", raw)
				return b, nil
			}
			if err := tg5RunCase(in.Case); err != nil {
				return nil, err
			}
			b, _ := json.Marshal(map[string]any{"op": "case", "case": in.Case})
			w.Send("app", raw)
			return b, nil
		},
		Reply: func(_ *tearhost.World, _ tearhost.Sent, _ tearhost.Raw) error { return nil },
	}
}

func init() {
	RegisterTear(
		tg5DefFor("tg5-pure", "pure"),
		tg5DefFor("tg5-cards", "cards"),
		tg5DefFor("tg5-onecard", "one"),
		tg5DefFor("tg5-evidence", "evidence"),
		tg5DefFor("tg5-terminal", "terminal"),
		tg5DefFor("tg5-member", "member"),
		tg5DefFor("tg5-contract", "contract"),
	)
}
