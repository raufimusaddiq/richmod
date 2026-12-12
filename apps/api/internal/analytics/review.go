package analytics

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/analyticscore"
)

type cycleReview struct {
	analyticscore.Facts
	PreviousCycleCashflow []string `json:"previousCycleCashflow"`
}

func (h *Handler) CycleReview(w http.ResponseWriter, r *http.Request) {
	household, ok := analyticsHousehold(w, r)
	if !ok {
		return
	}
	start := r.URL.Query().Get("cycle_start")
	if start != "" {
		if _, err := time.Parse("2006-01-02", start); err != nil {
			writeJSON(w, 400, map[string]string{"error": "cycle_start must be YYYY-MM-DD"})
			return
		}
	}
	history := analyticscore.DefaultHistory
	if raw := r.URL.Query().Get("history"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > analyticscore.MaxHistory {
			writeJSON(w, 400, map[string]string{"error": "history must be 1 to 12"})
			return
		}
		history = n
	}
	facts, err := analyticscore.LoadWithHistory(r.Context(), h.pool, household, start, cycleNow(h)(), history)
	if errors.Is(err, analyticscore.ErrCycleNotFound) {
		writeJSON(w, 404, map[string]string{"error": err.Error()})
		return
	}
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "unable to calculate cycle review"})
		return
	}
	slog.InfoContext(r.Context(), "CYCLE_REVIEW_OPENED", "version", facts.Version, "period_kind", facts.Period.Kind, "period_state", facts.Period.State)
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, 200, cycleReview{Facts: facts, PreviousCycleCashflow: facts.PreviousCashflow})
}
