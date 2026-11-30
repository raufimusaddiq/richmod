package httpx

import (
	"encoding/json"
	"net/http"
)

const MergeTargetCode = "MERGE_TARGET"

const (
	MergeSourceSalaryCode = "MERGE_SOURCE_SALARY"
	MergeTargetVoidedCode = "MERGE_TARGET_VOIDED"
	MergeCycleCode        = "MERGE_CYCLE"
)

func WriteConflict(w http.ResponseWriter, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusConflict)
	_ = json.NewEncoder(w).Encode(map[string]string{"code": code, "error": message})
}

func WriteMergeTargetRefusal(w http.ResponseWriter) {
	WriteConflict(w, MergeTargetCode, "Transaksi ini menjadi tujuan penggabungan yang masih aktif. Pisahkan penggabungannya dulu.")
}
