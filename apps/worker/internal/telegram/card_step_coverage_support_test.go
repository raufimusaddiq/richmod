package telegram

func bindingKindsFor(reviewType string) []string {
	switch {
	case reviewType == cycleReviewType:
		return []string{"CYCLE_RESIDUAL"}
	case payslipReviewType(reviewType), reviewType == missingAmountReviewType:
		return []string{cardKindProposal}
	case reviewType == "WEALTH_OBSERVATION_CONFIRMATION":
		return []string{"WEALTH_OBSERVATION"}
	case reviewType == bankReviewType:
		return []string{"BANK_FACTS"}
	case documentReviewType(reviewType), reviewType == "FINANCIAL_EMAIL_RESOLUTION", reviewType == "FINANCIAL_EMAIL_FACTS":
		return []string{cardKindEvidence}
	}
	return []string{"TRANSACTION"}
}

func conversationStatesFor(kind, reviewType string) []string {
	switch kind {
	case "CYCLE_RESIDUAL":
		return []string{"AWAITING_DETAIL", "AWAITING_CYCLE_ACCOUNT", "AWAITING_CYCLE_AMOUNT"}
	case cardKindProposal:
		return []string{"AWAITING_DETAIL", "AWAITING_DATE", "AWAITING_CONFIRMATION"}
	case "WEALTH_OBSERVATION":
		return []string{"AWAITING_DETAIL", "AWAITING_CONFIRMATION"}
	case "BANK_FACTS":
		return []string{"AWAITING_DETAIL", "AWAITING_DATE", "AWAITING_BANK_ACCOUNT", "AWAITING_CONFIRMATION"}
	case cardKindEvidence:
		return []string{"AWAITING_DETAIL", "AWAITING_CONFIRMATION", "AWAITING_CATEGORY"}
	}
	if evidenceReviewType(reviewType) {
		return []string{"AWAITING_DETAIL", "AWAITING_CONFIRMATION", "AWAITING_CATEGORY", "AWAITING_ASSET_WEALTH", "AWAITING_INVESTMENT_ACCOUNT", "AWAITING_MERCHANT_DECISION"}
	}
	return []string{"AWAITING_MERCHANT", "AWAITING_CATEGORY", "AWAITING_DATE", "AWAITING_MERCHANT_DECISION", "AWAITING_ASSET_WEALTH", "AWAITING_INVESTMENT_ACCOUNT"}
}
