package financialperiod

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/clock"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type fpDay struct {
	Date string `json:"date"`
}

type fpSeed struct {
	Day int `json:"day"`
}

type fpState struct {
	Seeded map[string]bool `json:"seeded"`
}

type fpApp struct {
	pool      *pgxpool.Pool
	household string
	user      string
	srcID     string
}

func init() {
	RegisterTear(financialPeriodDef())
}

func financialPeriodDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "financial-period",
			Description: "current period is the Jakarta calendar month or the salary cycle containing today",
			MaxSteps:    10,
		},
		NewState: func() any { return &fpState{Seeded: map[string]bool{}} },
		Open: func(ctx tearhost.Ctx) (any, error) {
			url := os.Getenv("TEST_DATABASE_URL")
			if url == "" {
				return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
			}
			pool, err := pgxpool.New(context.Background(), url)
			if err != nil {
				return nil, err
			}
			trial := testsupport.NewTrial(ctx, "financial-period")
			bg := context.Background()
			var household, user string
			if err := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household).Scan(&household); err != nil {
				pool.Close()
				return nil, err
			}
			if err := pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("fp-%s@example.test", trial.Prefix)).Scan(&user); err != nil {
				pool.Close()
				return nil, err
			}
			if _, err := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, household, user); err != nil {
				pool.Close()
				return nil, err
			}
			jkt := clock.HouseholdLocation()
			now := time.Now().In(jkt)
			future := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, jkt).AddDate(0, 2, 0)
			var srcEvent, srcTxn string
			if err := pool.QueryRow(bg, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'SYSTEM',$2,now(),decode(md5($2),'hex'),'RECEIVED') RETURNING id`, household, trial.ExternalID("seed-src")).Scan(&srcEvent); err != nil {
				pool.Close()
				return nil, err
			}
			if err := pool.QueryRow(bg, `INSERT INTO "transaction"(household_id,type,status,amount,transaction_at,description,created_by_user_id,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000,$2,'seed',$3,now()) RETURNING id`, household, future, user).Scan(&srcTxn); err != nil {
				_ = srcEvent
				pool.Close()
				return nil, err
			}
			var srcID string
			if err := pool.QueryRow(bg, `INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary,active) VALUES($1,$2,'Tear Employer',$3,true,true) RETURNING id`, household, user, trial.Prefix).Scan(&srcID); err != nil {
				pool.Close()
				return nil, err
			}
			return &fpApp{pool: pool, household: household, user: user, srcID: srcID}, nil
		},
		Close: func(app any) error {
			app.(*fpApp).pool.Close()
			return nil
		},
		Observe: func(any, tearhost.Ctx) tearhost.Raw { return tearhost.Raw(`{}`) },
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			instants := []any{
				"2026-09-06T18:00:00+08:00",
				"2026-09-30T23:30:00-05:00",
				"2026-10-01T02:00:00Z",
				"2026-12-31T20:00:00-05:00",
				"2027-01-01T05:00:00+08:00",
				"2026-08-25T00:30:00+07:00",
				"2026-08-24T23:30:00+07:00",
				"2026-02-28T12:00:00Z",
			}
			return []tearhost.Choice{
				tearhost.Generated("seed-paydate", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("seed-paydate")},
					tearhost.GenField{Name: "day", Gen: tearhost.GInt(-2, 2)},
					tearhost.GenField{Name: "instant", Gen: tearhost.GElement(instants...)},
				), 2),
				tearhost.Generated("check-instant", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("check-instant")},
					tearhost.GenField{Name: "instant", Gen: tearhost.GElement(instants...)},
				), 2),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			app := w.App.(*fpApp)
			st := w.State.(*fpState)
			var in struct {
				Op      string `json:"op"`
				Day     int    `json:"day"`
				Instant string `json:"instant"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			instant, ierr := time.Parse(time.RFC3339, in.Instant)
			if ierr != nil {
				return nil, tearhost.Assert("instant-parses", in.Instant)
			}
			bg := context.Background()
			jkt := clock.HouseholdLocation()
			base := time.Now().In(jkt)
			today := time.Date(base.Year(), base.Month(), base.Day(), 12, 0, 0, 0, jkt)
			if in.Op == "seed-paydate" {
				pay := today.AddDate(0, 0, in.Day)
				key := pay.Format("2006-01-02")
				if !st.Seeded[key] {
					var srcEvent, txnID string
					if err := app.pool.QueryRow(bg, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'SYSTEM',$2,now(),decode(md5($2),'hex'),'RECEIVED') RETURNING id`, app.household, key+"-"+app.household).Scan(&srcEvent); err != nil {
						return nil, err
					}
					if err := app.pool.QueryRow(bg, `INSERT INTO "transaction"(household_id,type,status,amount,transaction_at,description,created_by_user_id,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000,$2,'pay',$3,now()) RETURNING id`, app.household, pay, app.user).Scan(&txnID); err != nil {
						return nil, err
					}
					if _, err := app.pool.Exec(bg, `INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,$3,$4,1000,$5,'CONFIRMED',$6)`, app.srcID, app.household, key, key, txnID, srcEvent); err != nil {
						return nil, err
					}
					st.Seeded[key] = true
				}
			}
			probe := instant
			period, err := Current(bg, app.pool, app.household, probe)
			if err != nil {
				return nil, tearhost.Assert("period-resolves", err.Error())
			}
			b, _ := json.Marshal(map[string]any{"op": in.Op, "kind": period.Kind, "configured": period.Configured, "start": period.Start.Format(time.RFC3339), "end": period.End.Format(time.RFC3339), "probe": instant.Format(time.RFC3339)})
			return b, nil
		},
		Reply: func(_ *tearhost.World, _ tearhost.Sent, raw tearhost.Raw) error {
			var r struct {
				Op         string `json:"op"`
				Kind       string `json:"kind"`
				Configured bool   `json:"configured"`
				Start      string `json:"start"`
				End        string `json:"end"`
				Probe      string `json:"probe"`
			}
			if err := json.Unmarshal(raw, &r); err != nil {
				return err
			}
			instant, perr := time.Parse(time.RFC3339, r.Probe)
			if perr != nil {
				return tearhost.Assert("probe-parses", r.Probe)
			}
			jktDate := instant.In(clock.HouseholdLocation())
			probe := time.Date(jktDate.Year(), jktDate.Month(), jktDate.Day(), 0, 0, 0, 0, clock.HouseholdLocation())
			start, err1 := time.Parse(time.RFC3339, r.Start)
			end, err2 := time.Parse(time.RFC3339, r.End)
			if err1 != nil || err2 != nil {
				return tearhost.Assert("period-parses", r.Start+".."+r.End)
			}
			if _, off := start.Zone(); off != 7*60*60 {
				return tearhost.Assert("jakarta-midnight-start", fmt.Sprintf("offset %d for %s", off, r.Start))
			}
			if start.Hour() != 0 || start.Minute() != 0 || start.Second() != 0 {
				return tearhost.Assert("jakarta-midnight-start", "start not midnight Jakarta: "+r.Start)
			}
			if end.Hour() != 0 || end.Minute() != 0 || end.Second() != 0 {
				return tearhost.Assert("jakarta-midnight-end", "end not midnight Jakarta: "+r.End)
			}
			if !end.After(start) {
				return tearhost.Assert("period-positive", r.Start+".."+r.End)
			}
			if probe.Before(start) || !probe.Before(end) {
				return tearhost.Assert("period-contains-probe", fmt.Sprintf("probe %s outside %s..%s", r.Probe, r.Start, r.End))
			}
			if r.Kind == "CALENDAR_MONTH" {
				wantStart := time.Date(probe.Year(), probe.Month(), 1, 0, 0, 0, 0, clock.HouseholdLocation())
				if !start.Equal(wantStart) {
					return tearhost.Mismatch("calendar-month-start", wantStart.Format("2006-01-02"), start.Format("2006-01-02"))
				}
				if !end.Equal(start.AddDate(0, 1, 0)) {
					return tearhost.Mismatch("calendar-month-end", start.AddDate(0, 1, 0).Format("2006-01-02"), end.Format("2006-01-02"))
				}
				if r.Configured {
					return tearhost.Assert("calendar-unconfigured", "calendar month returned although configured")
				}
			} else if r.Kind == "CURRENT_CYCLE" {
				if !r.Configured {
					return tearhost.Assert("cycle-configured", "current cycle without configuration")
				}
			} else {
				return tearhost.Assert("period-kind-known", r.Kind)
			}
			_ = probe
			return nil
		},
		Check: func(w *tearhost.World) error {
			app := w.App.(*fpApp)
			bg := context.Background()
			jkt := clock.HouseholdLocation()
			instant, _ := time.Parse(time.RFC3339, "2026-09-06T18:00:00+08:00")
			now := instant.In(jkt)
			period, err := Current(bg, app.pool, app.household, instant)
			if err != nil {
				return err
			}
			if !period.Configured {
				if period.Kind != "CALENDAR_MONTH" {
					return tearhost.Assert("unconfigured-calendar", period.Kind)
				}
				wantStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, jkt)
				if !period.Start.Equal(wantStart) || !period.End.Equal(wantStart.AddDate(0, 1, 0)) {
					return tearhost.Mismatch("calendar-bounds", wantStart.Format(time.RFC3339), period.Start.Format(time.RFC3339))
				}
				return nil
			}
			if period.Kind != "CURRENT_CYCLE" {
				return tearhost.Assert("configured-cycle", period.Kind)
			}
			var starts, ends string
			if err := app.pool.QueryRow(bg, `SELECT COALESCE((SELECT max(pay_date)::text FROM salary_event WHERE household_id=$1 AND status='CONFIRMED' AND pay_date<=$2::date),''),COALESCE((SELECT min(pay_date)::text FROM salary_event WHERE household_id=$1 AND status='CONFIRMED' AND pay_date>$2::date),'')`, app.household, now.Format("2006-01-02")).Scan(&starts, &ends); err != nil {
				return err
			}
			if starts == "" {
				return tearhost.Assert("cycle-start-exists", "configured but no past pay date")
			}
			wantStart, _ := time.ParseInLocation("2006-01-02", starts, jkt)
			if !period.Start.Equal(wantStart) {
				return tearhost.Mismatch("cycle-start", wantStart.Format("2006-01-02"), period.Start.Format("2006-01-02"))
			}
			var wantEnd time.Time
			if ends != "" {
				wantEnd, _ = time.ParseInLocation("2006-01-02", ends, jkt)
			} else {
				wantEnd = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, jkt).AddDate(0, 0, 1)
			}
			if !period.End.Equal(wantEnd) {
				return tearhost.Mismatch("cycle-end", wantEnd.Format("2006-01-02"), period.End.Format("2006-01-02"))
			}
			return nil
		},
	}
}
