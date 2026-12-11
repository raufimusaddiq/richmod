package telegram

import (
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/reviewdec"
)

var producibleReviewTypes = reviewdec.ActiveReasons()

func guardSubject(reviewType string) reviewSubject {
	subject := reviewSubject{TransactionType: "EXPENSE"}
	if reviewType == bankReviewType {
		subject.Bank = &bankSubject{}
	}
	return subject
}

func telegramReviewLanes() map[string]bool {
	telegramLanes := map[string]bool{"CONFIRM_REVIEW": true, "IGNORE": true, "CLASSIFY_TRANSFER": true}
	telegramLanes["MERGE_EXISTING"] = true
	telegramLanes["CONFIRM_NEW_TRANSFER"] = true
	telegramLanes["SET_TRANSACTION_DATE"] = true
	telegramLanes["COMPLETE_BANK_FACTS"] = true
	telegramLanes["SET_AMOUNT"] = true
	for _, action := range []string{"ALLOCATE_RETAINED_BALANCE", "LEAVE_UNALLOCATED", "TRANSACTION_MISSING", "SET_PAY_DATE", "HOUSEHOLD_POLICY", "PRIMARY_SALARY", "ORDINARY_INCOME", "REPROCESS_DOCUMENT", "SET_FINANCIAL_EMAIL_ENTITIES", "SET_WEALTH_ACCOUNT", "RECORD_ASSET_PURCHASE"} {
		telegramLanes[action] = true
	}
	for _, action := range []string{"OWN_ACCOUNT", "HOUSEHOLD_ACCOUNT", "INVESTMENT_ACCOUNT", "EXPENSE", "ASSET_PURCHASE"} {
		telegramLanes[action] = true
	}
	return telegramLanes
}
