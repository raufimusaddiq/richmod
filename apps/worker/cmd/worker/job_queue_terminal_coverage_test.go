package main

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/worker/internal/queue"
)

func TestEverySettlingJobTypeHasATerminalFailureStep(t *testing.T) {
	payloads := map[string]string{
		"SEND_TELEGRAM_MESSAGE": `{"chat_id":1,"text":"retired"}`,
	}
	for _, jobType := range []string{
		"PROCESS_TELEGRAM_TEXT",
		"PROCESS_TELEGRAM_CARD_ANSWER",
		"PROCESS_TELEGRAM_CALLBACK",
		"SEND_TELEGRAM_MESSAGE",
		"PROCESS_BANK_EMAIL",
		"PROCESS_FINANCIAL_EMAIL",
		"PROCESS_FINANCIAL_EMAIL_PREVIEW",
		"PROCESS_DOCUMENT",
		"PROCESS_PAYSLIP",
		"PROCESS_RECEIPT",
		"PROCESS_TRANSACTION_SCREENSHOT",
		"GENERATE_INSIGHT",
	} {
		payload := payloads[jobType]
		if payload == "" {
			payload = "{}"
		}
		job := queue.Job{ID: "60000000-0000-4000-8000-000000000001", Type: jobType, Payload: json.RawMessage(payload)}
		if terminalStep(job, errors.New("model failure"), nil, nil, nil, nil, nil) == nil {
			t.Errorf("%s settles a row but has no final-failure step", jobType)
		}
	}
}
