package settings

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/api/internal/auth"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type sourceFixture struct {
	t         *testing.T
	handler   *Handler
	ctx       context.Context
	pool      *pgxpool.Pool
	household string
	user      string
	source    string
}

func newSourceFixture(t *testing.T, tested bool) *sourceFixture {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	stamp := testsupport.UniqueStamp()
	f := &sourceFixture{t: t, ctx: ctx, pool: pool, handler: NewHandler(pool)}
	f.must(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("bend source %d", stamp)).Scan(&f.household))
	f.must(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("bend-source-%d@example.test", stamp)).Scan(&f.user))
	f.must(pool.QueryRow(ctx, `INSERT INTO financial_email_source(household_id,provider_name,sender_address,capabilities,status,created_by_user_id) VALUES($1,'Provider','sender@example.test',ARRAY['CASH_MOVEMENT','WEALTH_VALUE']::text[],'DRAFT',$2) RETURNING id`, f.household, f.user).Scan(&f.source))
	status := "PENDING"
	if tested {
		status = "SUCCEEDED"
	}
	f.must(pool.QueryRow(ctx, `INSERT INTO financial_email_preview(household_id,financial_source_id,source_config_version,subject,body,status,created_by_user_id) SELECT $1,id,config_version,'subject','body',$4,$2 FROM financial_email_source WHERE id=$3 RETURNING id`, f.household, f.user, f.source, status).Scan(new(string)))
	return f
}

func (f *sourceFixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *sourceFixture) patch(body string) int {
	f.t.Helper()
	req := httptest.NewRequest(http.MethodPatch, "/api/settings/financial-email-sources/"+f.source, strings.NewReader(body))
	req.SetPathValue("id", f.source)
	req = req.WithContext(auth.ContextWithPrincipal(req.Context(), auth.Principal{UserID: f.user, HouseholdID: f.household, HasHousehold: true, HouseholdRole: "OWNER"}))
	rec := httptest.NewRecorder()
	f.handler.FinancialEmailSources(rec, req)
	return rec.Code
}

func (f *sourceFixture) world() string {
	f.t.Helper()
	var status string
	var cfg string
	f.must(f.pool.QueryRow(f.ctx, `SELECT s.status, CASE WHEN EXISTS (SELECT 1 FROM financial_email_preview p WHERE p.financial_source_id=s.id AND p.household_id=s.household_id AND p.source_config_version=s.config_version) THEN 'match' ELSE 'stale' END FROM financial_email_source s WHERE s.id=$1`, f.source).Scan(&status, &cfg))
	return status + "/" + cfg
}

func sourceSequences(t *testing.T) [][]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "verify", "bend", "financial_email", "sequences.txt"))
	if err != nil {
		t.Fatal(err)
	}
	out := [][]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		fields := strings.Split(line, "|")
		if fields[0] != "S" {
			continue
		}
		out = append(out, fields[1:])
	}
	return out
}

func TestFinancialEmailSourceStatusMatchesTheBendModel(t *testing.T) {
	sequences := sourceSequences(t)
	if len(sequences) == 0 {
		t.Fatal("no source sequences")
	}
	for _, fields := range sequences {
		fields := fields
		t.Run(fields[0]+"-"+fields[1], func(t *testing.T) {
			f := newSourceFixture(t, fields[0] == "tested")
			for i, event := range strings.Split(fields[1], "") {
				switch event {
				case "A":
					if code := f.patch(`{"status":"ACTIVE"}`); code != 204 && code != 400 {
						t.Fatalf("activate http %d", code)
					}
				case "D":
					if code := f.patch(`{"status":"DISABLED"}`); code != 204 {
						t.Fatalf("disable http %d", code)
					}
				case "E":
					if code := f.patch(`{"providerName":"Provider Two"}`); code != 204 && code != 409 {
						t.Fatalf("edit http %d", code)
					}
				default:
					t.Fatalf("unknown event %q", event)
				}
				want := strings.Split(fields[i+3], "/")
				if got := f.world(); got != want[0]+"/"+want[2] {
					t.Fatalf("%s after %s: source=%s model=%s/%s", fields[1], event, got, want[0], want[2])
				}
			}
		})
	}
}
