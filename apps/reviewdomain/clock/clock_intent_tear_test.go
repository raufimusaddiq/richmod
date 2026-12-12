package clock

import (
	"encoding/json"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type clockOp struct {
	Op    string `json:"op"`
	Hour  int64  `json:"hour"`
	Month int64  `json:"month"`
	Day   int64  `json:"day"`
}

func init() {
	RegisterTear(tearhost.TestDef{
		Info:    tearhost.TestInfo{ID: "household-clock", Description: "household timezone is Asia/Jakarta UTC+7 with no DST", MaxSteps: 6, Hosts: []string{"app"}},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{tearhost.Generated("instant", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("instant")},
				tearhost.GenField{Name: "hour", Gen: tearhost.GInt(0, 23)},
				tearhost.GenField{Name: "month", Gen: tearhost.GInt(1, 12)},
				tearhost.GenField{Name: "day", Gen: tearhost.GInt(1, 28)},
			), 4)}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var o clockOp
			if err := json.Unmarshal(raw, &o); err != nil {
				return nil, err
			}
			instant := time.Date(2026, time.Month(o.Month), int(o.Day), int(o.Hour), 0, 0, 0, time.UTC)
			name, offset := instant.In(HouseholdLocation()).Zone()
			local := instant.In(HouseholdLocation())
			out, _ := json.Marshal(map[string]any{"name": name, "offset": offset, "localHour": local.Hour(), "localDay": local.Day(), "hour": o.Hour})
			w.Send("app", raw)
			return out, nil
		},
		Reply: func(w *tearhost.World, sent tearhost.Sent, reply tearhost.Raw) error {
			var got struct {
				Name      string `json:"name"`
				Offset    int    `json:"offset"`
				LocalHour int    `json:"localHour"`
				LocalDay  int    `json:"localDay"`
				Hour      int64  `json:"hour"`
			}
			if err := json.Unmarshal(reply, &got); err != nil {
				return err
			}
			if got.Name != "WIB" && got.Name != HouseholdTimezone {
				return tearhost.Assert("household-zone-name", got.Name)
			}
			if got.Offset != 7*60*60 {
				return tearhost.Assert("household-zone-offset-plus-seven", string(rune(got.Offset)))
			}
			wantHour := int((got.Hour + 7) % 24)
			if got.LocalHour != wantHour {
				return tearhost.Assert("household-zone-shifts-hour", "hour mismatch")
			}
			return nil
		},
	})
}
