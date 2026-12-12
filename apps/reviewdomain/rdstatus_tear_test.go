package reviewdomain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type rdsAction struct {
	Op       string `json:"op"`
	Subject  int    `json:"subject"`
	To       string `json:"to"`
	Role     string `json:"role"`
	Kind     string `json:"kind"`
	Amount   int64  `json:"amount"`
	OffsetH  int    `json:"offsetH"`
	Merchant string `json:"merchant"`
	Foreign  bool   `json:"foreign"`
}

type rdsReply struct {
	Op     string `json:"op"`
	Status string `json:"status,omitempty"`
	Err    string `json:"err,omitempty"`
	Code   string `json:"code,omitempty"`
	Tx     string `json:"tx,omitempty"`
}

func init() {
	RegisterTear(rdsDef())
}

func rdsDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "rd-status",
			Description: "transaction status machine, DB guards, salary sync, cross-household isolation",
			MaxSteps:    14,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return &rdmState{} },
		Open:     rdmOpen,
		Close:    rdmClose,
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"tx": app.(*rdmApp).txCount()})
			return b
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			a := w.App.(*rdmApp)
			n := a.txCount()
			choices := []tearhost.Choice{
				tearhost.Generated("seed", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("seed")},
					tearhost.GenField{Name: "to", Gen: tearhost.GElement(rdmStatuses()...)},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("EXPENSE", "INCOME")},
					tearhost.GenField{Name: "foreign", Gen: tearhost.GBool()},
				), 3),
			}
			if n == 0 {
				return choices, nil
			}
			idx := tearhost.GInt(0, int64(n-1))
			choices = append(choices,
				tearhost.Generated("raw-set", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("raw-set")},
					tearhost.GenField{Name: "subject", Gen: idx},
					tearhost.GenField{Name: "to", Gen: tearhost.GElement(rdmStatuses()...)},
					tearhost.GenField{Name: "role", Gen: tearhost.GElement("none", "target", "source", "both", "salary")},
				), 4),
				tearhost.Generated("raw-merge", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("raw-merge")},
					tearhost.GenField{Name: "subject", Gen: idx},
					tearhost.GenField{Name: "to", Gen: tearhost.GElement(rdmStatuses()...)},
				), 2),
				tearhost.Generated("raw-unmerge", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("raw-unmerge")},
					tearhost.GenField{Name: "subject", Gen: idx},
				), 2),
				tearhost.Generated("salary-mark", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("salary-mark")},
					tearhost.GenField{Name: "subject", Gen: idx},
				), 1),
			)
			return choices, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := rdsRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: rdsRound,
		Check: rdsCheck,
	}
}

func rdsRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*rdmApp)
	acts := make([]rdsAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	before := a.txSnapshot()
	results := make([]rdsResult, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i].reply, results[i].err = rdsDo(a, acts[i])
		}(i)
	}
	wg.Wait()
	for i := range results {
		if results[i].err != nil {
			return nil, results[i].err
		}
	}
	if err := rdsCheckRound(a, acts, results, before); err != nil {
		return nil, err
	}
	out := make([]tearhost.Raw, len(results))
	for i, r := range results {
		out[i], _ = json.Marshal(r.reply)
	}
	return out, nil
}

func rdsSeed(a *rdmApp, act rdsAction) string {
	hh := a.household
	if act.Foreign {
		hh = a.foreignHH
	}
	now := time.Now().UTC()
	typ := act.Kind
	if typ == "" {
		typ = "EXPENSE"
	}
	id := a.insertTx(hh, typ, act.To, 10000, now, "Fixture shop", "")
	if hh == a.household {
		a.mu.Lock()
		a.txIDs = append(a.txIDs, id)
		a.txKind[id] = typ
		a.mu.Unlock()
	}
	return id
}

func rdsDo(a *rdmApp, act rdsAction) (rdsReply, error) {
	switch act.Op {
	case "seed":
		id := rdsSeed(a, act)
		return rdsReply{Op: act.Op, Status: act.To, Tx: id}, nil
	case "raw-set":
		id := a.txAt(act.Subject)
		if id == "" {
			return rdsReply{Op: act.Op}, nil
		}
		err := rdsRawSet(a, id, act.To, act.Role)
		status := a.txStatus(id)
		code := ""
		if err != nil {
			code = rdsConstraint(err)
		}
		return rdsReply{Op: act.Op, Status: status, Err: errString(err), Code: code, Tx: id}, nil
	case "raw-merge":
		src := a.txAt(act.Subject)
		if src == "" {
			return rdsReply{Op: act.Op}, nil
		}
		target := a.insertTx(a.household, "EXPENSE", act.To, 10000, time.Now().UTC(), "Target shop", "")
		a.mu.Lock()
		a.txIDs = append(a.txIDs, target)
		a.txKind[target] = "EXPENSE"
		a.mu.Unlock()
		err := a.inTx(func(tx pgx.Tx) error {
			if _, err := tx.Exec(a.ctx, `INSERT INTO reconciliation_merge(household_id,source_transaction_id,target_transaction_id,status,created_by_user_id) VALUES($1,$2,$3,'ACTIVE',$4)`, a.household, src, target, a.user); err != nil {
				return err
			}
			_, err := tx.Exec(a.ctx, `UPDATE transaction SET status='VOIDED',voided_at=now(),confirmed_at=NULL,updated_at=now() WHERE id=$1`, src)
			return err
		})
		return rdsReply{Op: act.Op, Status: a.txStatus(src), Err: errString(err), Code: rdsConstraint(err), Tx: src}, nil
	case "raw-unmerge":
		src := a.txAt(act.Subject)
		if src == "" {
			return rdsReply{Op: act.Op}, nil
		}
		err := a.inTx(func(tx pgx.Tx) error {
			var mergeID string
			if err := tx.QueryRow(a.ctx, `SELECT id::text FROM reconciliation_merge WHERE household_id=$1 AND source_transaction_id=$2 AND status='ACTIVE' ORDER BY created_at DESC LIMIT 1`, a.household, src).Scan(&mergeID); err != nil {
				return nil
			}
			if _, err := tx.Exec(a.ctx, `UPDATE reconciliation_merge SET status='REVERSED',reversed_at=now() WHERE id=$1`, mergeID); err != nil {
				return err
			}
			_, err := tx.Exec(a.ctx, `UPDATE transaction SET status='NEEDS_REVIEW',confirmed_at=NULL,voided_at=NULL,updated_at=now() WHERE id=$1`, src)
			return err
		})
		return rdsReply{Op: act.Op, Status: a.txStatus(src), Err: errString(err), Code: rdsConstraint(err), Tx: src}, nil
	case "salary-mark":
		id := a.txAt(act.Subject)
		if id == "" {
			return rdsReply{Op: act.Op}, nil
		}
		func() {
			defer func() { _ = recover() }()
			a.seedPayslipEvidence(id)
		}()
		err := a.inTx(func(tx pgx.Tx) error {
			_, err := MarkPayslipIncomeAsSalary(a.ctx, tx, MarkSalaryCommand{HouseholdID: a.household, UserID: a.user, TransactionID: id})
			return err
		})
		rep := rdsReply{Op: act.Op, Status: a.txStatus(id), Err: errString(err), Tx: id}
		if err == nil {
			var typ string
			_ = a.pool.QueryRow(a.ctx, `SELECT type FROM transaction WHERE id=$1`, id).Scan(&typ)
			if typ != "INCOME" || a.txStatus(id) != "CONFIRMED" {
				return rep, tearhost.Assert("salary-mark-eligibility", fmt.Sprintf("marked %s/%s", typ, a.txStatus(id)))
			}
		}
		return rep, nil
	}
	return rdsReply{Op: act.Op}, nil
}

func rdsRawSet(a *rdmApp, id, to, role string) error {
	if role == "" || role == "none" {
		return a.inTx(func(tx pgx.Tx) error {
			_, err := tx.Exec(a.ctx, `UPDATE transaction SET status=$2,confirmed_at=CASE WHEN $2='CONFIRMED' THEN now() END,voided_at=CASE WHEN $2='VOIDED' THEN now() END,updated_at=now() WHERE id=$1`, id, to)
			return err
		})
	}
	return rdsRoleProbe(a, id, role, to)
}

func rdsRoleProbe(a *rdmApp, id, role, to string) error {
	tx, err := a.pool.Begin(a.ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(a.ctx)
	other := func(status string) string {
		var oid string
		if err := tx.QueryRow(a.ctx, `INSERT INTO transaction(household_id,type,purpose,status,amount,currency,transaction_at,counterparty_name,confirmed_at,voided_at) VALUES($1,'INCOME','GENERAL',$2,10000,'IDR',now(),'Other shop',CASE WHEN $2='CONFIRMED' THEN now() END,CASE WHEN $2='VOIDED' THEN now() END) RETURNING id`, a.household, status).Scan(&oid); err != nil {
			panic(err)
		}
		return oid
	}
	if _, err := tx.Exec(a.ctx, `SET LOCAL session_replication_role = replica`); err != nil {
		return err
	}
	addMerge := func(src, tgt string) error {
		var n int
		if err := tx.QueryRow(a.ctx, `SELECT count(*) FROM reconciliation_merge WHERE household_id=$1 AND source_transaction_id=$2 AND status='ACTIVE'`, a.household, src).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return nil
		}
		_, err := tx.Exec(a.ctx, `INSERT INTO reconciliation_merge(household_id,source_transaction_id,target_transaction_id,status,created_by_user_id) VALUES($1,$2,$3,'ACTIVE',$4)`, a.household, src, tgt, a.user)
		return err
	}
	switch role {
	case "target", "both":
		v := other("VOIDED")
		if err := addMerge(v, id); err != nil {
			return err
		}
		if role == "both" {
			c := other("CONFIRMED")
			if err := addMerge(id, c); err != nil {
				return err
			}
		}
	case "source":
		c := other("CONFIRMED")
		if err := addMerge(id, c); err != nil {
			return err
		}
	case "salary":
		var from string
		if err := tx.QueryRow(a.ctx, `SELECT status FROM transaction WHERE id=$1`, id).Scan(&from); err != nil {
			return err
		}
		salStatus := "VOIDED"
		if from == "CONFIRMED" {
			salStatus = "CONFIRMED"
		}
		if _, err := tx.Exec(a.ctx, `SET LOCAL session_replication_role = origin`); err != nil {
			return err
		}
		stamp := a.stamp()
		var sourceTx string
		if err := tx.QueryRow(a.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'PROCESSED') RETURNING id`, a.household, "salary-"+stamp, []byte(stamp)).Scan(&sourceTx); err != nil {
			return err
		}
		var salarySource string
		if err := tx.QueryRow(a.ctx, `INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Fixture employer '||$3,'fixture employer '||$3,false) ON CONFLICT (household_id,normalized_employer) WHERE active DO UPDATE SET updated_at=now() RETURNING id`, a.household, a.user, stamp).Scan(&salarySource); err != nil {
			return err
		}
		if _, err := tx.Exec(a.ctx, `INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,currency,transaction_id,status,source_event_id) VALUES($1,$2,to_date('2026-01','YYYY-MM'),current_date,10000,'IDR',$3,$4,$5)`, salarySource, a.household, id, salStatus, sourceTx); err != nil {
			return err
		}
		if _, err := tx.Exec(a.ctx, `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(a.ctx, `SET LOCAL session_replication_role = origin`); err != nil {
		return err
	}
	if _, err := tx.Exec(a.ctx, `SAVEPOINT attempt`); err != nil {
		return err
	}
	_, err = tx.Exec(a.ctx, `UPDATE transaction SET status=$2,confirmed_at=CASE WHEN $2='CONFIRMED' THEN now() END,voided_at=CASE WHEN $2='VOIDED' THEN now() END,updated_at=now() WHERE id=$1`, id, to)
	if err != nil {
		_, _ = tx.Exec(a.ctx, `ROLLBACK TO SAVEPOINT attempt`)
	}
	return err
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func rdsConstraint(err error) string {
	if err == nil {
		return ""
	}
	if rdmRefusedBy(err, "") {
		return "refused"
	}
	return "error"
}

func rdsLegalPair(from, to string) bool {
	switch from + ">" + to {
	case "NEEDS_REVIEW>CONFIRMED", "NEEDS_REVIEW>VOIDED", "CONFIRMED>VOIDED", "CONFIRMED>NEEDS_REVIEW", "VOIDED>NEEDS_REVIEW":
		return true
	}
	return from == to
}

type rdsResult struct {
	reply rdsReply
	err   error
}

func rdsCheckRound(a *rdmApp, acts []rdsAction, results []rdsResult, before map[string]string) error {
	sameTx := map[string]int{}
	for _, r := range results {
		if r.reply.Tx != "" {
			sameTx[r.reply.Tx]++
		}
	}
	for i, r := range results {
		if len(results) > 1 && sameTx[r.reply.Tx] > 1 {
			continue
		}
		act := acts[i]
		rep := r.reply
		if rep.Tx == "" {
			continue
		}
		after := a.txStatus(rep.Tx)
		prev, had := before[rep.Tx]
		switch act.Op {
		case "raw-set":
			if act.Role == "none" || act.Role == "" {
				if act.To == prev {
					if rep.Err != "" {
						return tearhost.Assert("status-same-status-accepted", fmt.Sprintf("same-status %s->%s refused: %s", prev, act.To, rep.Err))
					}
					if after != prev {
						return tearhost.Assert("status-same-status-accepted", fmt.Sprintf("same-status %s moved to %s", prev, after))
					}
					continue
				}
				legal := rdsLegalPair(prev, act.To)
				liveTarget := prev != "" && act.To == "VOIDED" && a.countWhere(`SELECT count(*) FROM reconciliation_merge WHERE household_id=$1 AND target_transaction_id=$2 AND status='ACTIVE'`, a.household, rep.Tx) > 0 && a.countWhere(`SELECT count(*) FROM reconciliation_merge WHERE household_id=$1 AND source_transaction_id=$2 AND status='ACTIVE'`, a.household, rep.Tx) == 0
				if had && liveTarget {
					legal = false
				}
				if had && legal && act.To == "NEEDS_REVIEW" && prev == "VOIDED" {
					legal = false
				}
				if had && legal && act.To == "NEEDS_REVIEW" && prev == "CONFIRMED" && a.countWhere(`SELECT count(*) FROM salary_event WHERE transaction_id=$1 AND status='CONFIRMED'`, rep.Tx) > 0 {
					legal = false
				}
				if rep.Err == "" && !legal {
					return tearhost.Assert("status-transition-legal", fmt.Sprintf("%s->%s accepted", prev, act.To))
				}
				if rep.Err != "" && legal && had {
					return tearhost.Assert("status-legal-accepted", fmt.Sprintf("legal %s->%s refused: %s", prev, act.To, rep.Err))
				}
				if rep.Err == "" && legal && after != act.To {
					return tearhost.Assert("status-legal-accepted", fmt.Sprintf("legal %s->%s ended %s", prev, act.To, after))
				}
			}
			if act.Role == "salary" && prev == "CONFIRMED" && act.To == "NEEDS_REVIEW" && rep.Err == "" {
				return tearhost.Assert("salary-reopen-refused", "confirmed salary transaction reopened raw")
			}
			if act.Role == "target" && act.To == "VOIDED" && prev != "VOIDED" && rep.Err == "" {
				return tearhost.Assert("merge-target-never-voided", "live merge target void accepted by probe")
			}
			if act.To == prev && rep.Err != "" && act.Role != "salary" {
				return tearhost.Assert("status-same-status-accepted", fmt.Sprintf("same-status %s->%s refused: %s", prev, act.To, rep.Err))
			}
			if prev == "VOIDED" && act.To == "NEEDS_REVIEW" && act.Role != "reversing" && rep.Err == "" {
				return tearhost.Assert("revive-requires-reversal", "voided row revived without reversal")
			}
			if act.Role == "salary" && prev == "CONFIRMED" && act.To == "NEEDS_REVIEW" && rep.Err != "" && !rdmRefusedBy(errors.New(rep.Err), "transaction_confirmed_salary_event") && rep.Code != "refused" {
				if !strings.Contains(rep.Err, "transaction_confirmed_salary_event") && !rdmRefusedBy(errors.New(rep.Err), "") {
					return tearhost.Assert("salary-reopen-refused", fmt.Sprintf("unexpected error %s", rep.Err))
				}
			}
		case "raw-merge":
			if act.To == "VOIDED" && rep.Err == "" {
				return tearhost.Assert("merge-target-not-voided", "merge into voided target accepted")
			}
			if rep.Err == "" {
				var active int
				if err := a.pool.QueryRow(a.ctx, `SELECT count(*) FROM reconciliation_merge WHERE household_id=$1 AND source_transaction_id=$2 AND status='ACTIVE'`, a.household, rep.Tx).Scan(&active); err == nil && active > 0 && a.txStatus(rep.Tx) != "VOIDED" {
					return tearhost.Assert("merge-source-voided", "active merge source not voided")
				}
			}
			if rep.Err == "" && after != "VOIDED" {
				var active int
				_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM reconciliation_merge WHERE household_id=$1 AND source_transaction_id=$2 AND status='ACTIVE'`, a.household, rep.Tx).Scan(&active)
				if active > 0 {
					return tearhost.Assert("merge-source-voided", "merge accepted but source not voided")
				}
			}
		case "raw-unmerge":
			if rep.Err == "" && prev == "VOIDED" && after == "NEEDS_REVIEW" {
				still := a.countWhere(`SELECT count(*) FROM reconciliation_merge WHERE household_id=$1 AND source_transaction_id=$2 AND status='ACTIVE'`, a.household, rep.Tx)
				if still > 0 {
					return tearhost.Assert("unmerge-revives-source", "revived source still has ACTIVE merge")
				}
			}
		case "seed":
			if rep.Err != "" {
				return tearhost.Assert("seed-succeeds", rep.Err)
			}
			if had {
				continue
			}
		}
	}
	return nil
}

func rdsCheck(w *tearhost.World) error {
	a := w.App.(*rdmApp)
	a.mu.Lock()
	ids := append([]string(nil), a.txIDs...)
	a.mu.Unlock()
	for _, id := range ids {
		var status, typ string
		if err := a.pool.QueryRow(a.ctx, `SELECT status,type FROM transaction WHERE id=$1`, id).Scan(&status, &typ); err != nil {
			return err
		}
		var salStatus string
		err := a.pool.QueryRow(a.ctx, `SELECT COALESCE((SELECT status FROM salary_event WHERE transaction_id=$1 ORDER BY created_at DESC,id DESC LIMIT 1),'NONE')`, id).Scan(&salStatus)
		if err != nil {
			return err
		}
		if salStatus == "CONFIRMED" && status != "CONFIRMED" {
			return tearhost.Assert("salary-follows-transaction", fmt.Sprintf("tx %s status=%s salary=CONFIRMED", id, status))
		}
		if salStatus == "VOIDED" && status == "CONFIRMED" {
			return tearhost.Assert("salary-follows-transaction", fmt.Sprintf("tx %s status=%s salary=VOIDED", id, status))
		}
		var activeSource int
		if err := a.pool.QueryRow(a.ctx, `SELECT count(*) FROM reconciliation_merge WHERE household_id=$1 AND source_transaction_id=$2 AND status='ACTIVE'`, a.household, id).Scan(&activeSource); err != nil {
			return err
		}
		if activeSource > 0 && status != "VOIDED" {
			return tearhost.Assert("merge-source-voided", fmt.Sprintf("active source %s status=%s", id, status))
		}
		var activeTarget, isSource int
		if err := a.pool.QueryRow(a.ctx, `SELECT count(*) FROM reconciliation_merge WHERE household_id=$1 AND target_transaction_id=$2 AND status='ACTIVE'`, a.household, id).Scan(&activeTarget); err != nil {
			return err
		}
		if err := a.pool.QueryRow(a.ctx, `SELECT count(*) FROM reconciliation_merge WHERE household_id=$1 AND source_transaction_id=$2 AND status='ACTIVE'`, a.household, id).Scan(&isSource); err != nil {
			return err
		}
		protected := activeTarget > 0 && isSource == 0
		if protected && status == "VOIDED" {
			live, err := rdmChainLive(a.pool, a.ctx, a.household, id, 0)
			if err != nil {
				return err
			}
			if !live {
				return tearhost.Assert("merge-target-live", fmt.Sprintf("protected target %s voided with no live chain end", id))
			}
		}
		if salStatus != "NONE" && activeSource > 0 {
			return tearhost.Assert("no-salary-on-merge-source", fmt.Sprintf("source %s has salary %s", id, salStatus))
		}
	}
	rows, err := a.pool.Query(a.ctx, `SELECT source_transaction_id::text,target_transaction_id::text FROM reconciliation_merge WHERE household_id=$1 AND status='ACTIVE'`, a.household)
	if err != nil {
		return err
	}
	defer rows.Close()
	edges := map[string]string{}
	for rows.Next() {
		var s, t string
		if err := rows.Scan(&s, &t); err != nil {
			return err
		}
		if prev, dup := edges[s]; dup && prev != t {
			return tearhost.Assert("merge-source-single-active", fmt.Sprintf("source %s has two active targets", s))
		}
		edges[s] = t
	}
	for s := range edges {
		seen := map[string]bool{}
		cur := s
		for {
			if seen[cur] {
				return tearhost.Assert("merge-acyclic", "cycle through "+s)
			}
			seen[cur] = true
			nxt, ok := edges[cur]
			if !ok {
				break
			}
			cur = nxt
		}
	}
	return nil
}

func rdmChainLive(pool interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, ctx context.Context, hh, id string, depth int) (bool, error) {
	if depth > 4 {
		return false, nil
	}
	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM transaction WHERE id=$1`, id).Scan(&status); err != nil {
		return false, err
	}
	if status != "VOIDED" {
		return true, nil
	}
	var target string
	err := pool.QueryRow(ctx, `SELECT target_transaction_id::text FROM reconciliation_merge WHERE household_id=$1 AND source_transaction_id=$2 AND status='ACTIVE' ORDER BY created_at DESC LIMIT 1`, hh, id).Scan(&target)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if target == "" {
		return false, nil
	}
	next, err := rdmChainLive(pool, ctx, hh, target, depth+1)
	if err != nil {
		return false, err
	}
	return next, nil
}

func (a *rdmApp) seedPayslipEvidence(txID string) {
	var has int
	_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM transaction_evidence WHERE transaction_id=$1 AND evidence_type='PAYSLIP_IMAGE'`, txID).Scan(&has)
	if has > 0 {
		return
	}
	var document string
	attachment := a.insertAttachment(a.household)
	source := a.insertSource(a.household, "PROCESSED")
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'PAYSLIP','EXTRACTED') RETURNING id`, a.household, source, attachment).Scan(&document); err != nil {
		return
	}
	a.exec(`INSERT INTO document_extraction(document_id,stage,schema_version,output_json,validated) VALUES($1,'PAYSLIP','1','{"period":"2026-05"}'::jsonb,true)`, document)
	a.exec(`UPDATE transaction_evidence SET evidence_type='PAYSLIP_IMAGE',metadata_json=jsonb_build_object('document_id',$2::text) WHERE transaction_id=$1`, txID, document)
	a.exec(`UPDATE transaction SET counterparty_name='Fixture employer' WHERE id=$1`, txID)
}
