package tearhost

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"runtime/debug"
	"strings"
)

type request struct {
	id           uint64
	op           string
	fields       map[string]json.RawMessage
	raw          []byte
	seed         uint64
	nowNs        uint64
	node         string
	nodes        []string
	urls         map[string]string
	dataDir      string
	sharedDir    string
	hasShared    bool
	recordDir    string
	hasRecord    bool
	test         string
	hasTest      bool
	bug          *string
	restart      bool
	action       Raw
	deliver      Raw
	hasDeliver   bool
	timers       bool
	hasTimers    bool
	schedulesRaw Raw
	callsN       int
	calls        []OpenCall
}

type session struct {
	testIdx        int
	node           string
	nowNs          uint64
	step           int
	stepOpen       bool
	world          *World
	ctx            Ctx
	round          []queuedAct
	roundExpected  int
	pendingReplies []pendingReply
}

type queuedAct struct {
	id     uint64
	action Raw
	nowNs  uint64
}

type pendingReply struct {
	sent  Sent
	reply Raw
}

func ServeOn(r io.Reader, w io.Writer, tests ...TestDef) error {
	if err := validateTests(tests); err != nil {
		return err
	}
	br := bufio.NewReader(r)
	re := newReassembler()
	var sess *session
	for {
		frame, err := readFrame(br, re)
		if err == io.EOF {
			if sess != nil && len(sess.round) > 0 {
				_ = flushRound(sess, tests, w)
			}
			return nil
		}
		if err != nil {
			var se *strayError
			if errors.As(err, &se) {
				continue
			}
			return err
		}
		req, derr := decodeRequest(frame)
		if derr != nil {
			if id, ok := replyIDOf(frame); ok {
				_ = writeReply(w, replyFrame{id: id, body: plainFailBody("protocol", derr.Error())})
			}
			return derr
		}
		if herr := handle(&sess, req, tests, w); herr != nil {
			return herr
		}
	}
}

func (s *session) beginStep() (int, bool) {
	opened := !s.stepOpen
	if opened {
		s.step++
	}
	s.stepOpen = false
	return s.step, opened
}

func (s *session) beginChoices() (int, bool) {
	opened := !s.stepOpen
	if opened {
		s.step++
	}
	s.stepOpen = true
	return s.step, opened
}

func max64(a, b uint64) uint64 {
	if b > a {
		return b
	}
	return a
}

func touchNow(s *session, nowNs uint64) {
	s.nowNs = max64(s.nowNs, nowNs)
	s.world.Ctx.NowNs = s.nowNs
}

func handle(sess **session, req *request, tests []TestDef, w io.Writer) error {
	switch req.op {
	case "describe":
		return writeReply(w, describeReply(req.id, tests))
	case "open":
		return handleOpen(sess, req, tests, w)
	case "close":
		if *sess == nil {
			return writeReply(w, replyFrame{id: req.id, body: plainFailBody("not-open", fmt.Sprintf("a trial starts with 'open' (got close id %d)", req.id))})
		}
		s := *sess
		if len(s.round) > 0 {
			if err := flushRound(s, tests, w); err != nil {
				return err
			}
		}
		td := tests[s.testIdx]
		if err := writeReply(w, replyFrame{id: req.id, body: okPlain(), sess: s, td: &td}); err != nil {
			return err
		}
		if td.Close != nil {
			_ = callErr(func() error { return td.Close(s.world.App) })
		}
		*sess = nil
		return nil
	}
	if *sess == nil {
		msg := fmt.Sprintf("a trial starts with 'open' (got %s id %d)", req.op, req.id)
		return writeReply(w, replyFrame{id: req.id, body: plainFailBody("not-open", msg)})
	}
	s := *sess
	td := tests[s.testIdx]
	if req.node != "" && req.node != s.node {
		msg := fmt.Sprintf("no node '%s' on this host (it holds '%s')", req.node, s.node)
		return writeReply(w, replyFrame{id: req.id, body: plainFailBody("unknown-node", msg), sess: s, td: &td})
	}
	flush := func() error {
		if len(s.round) > 0 {
			return flushRound(s, tests, w)
		}
		return nil
	}
	switch req.op {
	case "act":
		return handleAct(s, req, tests, w)
	case "turn":
		if err := flush(); err != nil {
			return err
		}
		touchNow(s, req.nowNs)
		if req.hasDeliver {
			return writeReply(w, replyFrame{id: req.id, body: plainFailBody("protocol", "turn with 'deliver' is for process hosts only"), sess: s, td: &td})
		}
		return writeReply(w, replyFrame{id: req.id, body: okPlain(), sess: s, td: &td})
	case "settle":
		if err := flush(); err != nil {
			return err
		}
		touchNow(s, req.nowNs)
		snap := settleSnapshot(s, td)
		return writeReply(w, replyFrame{id: req.id, body: okResult(snap), sess: s, td: &td})
	case "evict":
		return writeReply(w, replyFrame{id: req.id, body: plainFailBody("protocol", "a single-node host's node isn't evicted"), sess: s, td: &td})
	case "choices":
		if err := flush(); err != nil {
			return err
		}
		touchNow(s, req.nowNs)
		s.world.Calls = req.calls
		step, _ := s.beginChoices()
		s.world.Step = step
		res, ferr := callChoices(td, s.world)
		var body replyBody
		if ferr != nil {
			body = failFromErr(ferr)
		} else if rawRes, cerr := choicesResultRaw(res); cerr != nil {
			body = plainFailBody("defect", cerr.Error())
		} else {
			body = okResult(rawRes)
		}
		return writeReply(w, replyFrame{id: req.id, body: body, sess: s, td: &td})
	case "check":
		if err := flush(); err != nil {
			return err
		}
		touchNow(s, req.nowNs)
		s.world.Calls = req.calls
		if td.Check == nil {
			return writeReply(w, replyFrame{id: req.id, body: okPlain(), sess: s, td: &td})
		}
		if err := callErr(func() error { return td.Check(s.world) }); err != nil {
			return writeReply(w, replyFrame{id: req.id, body: failFromErr(err), sess: s, td: &td})
		}
		return writeReply(w, replyFrame{id: req.id, body: okPlain(), sess: s, td: &td})
	case "reply":
		if err := flush(); err != nil {
			return err
		}
		touchNow(s, req.nowNs)
		s.world.Calls = req.calls
		pend := s.pendingReplies
		s.pendingReplies = nil
		if td.Reply == nil {
			return writeReply(w, replyFrame{id: req.id, body: okPlain(), sess: s, td: &td})
		}
		for i := range pend {
			p := pend[i]
			if err := callReply(td, s.world, p); err != nil {
				body := prefixReplyFailure(failFromErr(err), p.sent)
				return writeReply(w, replyFrame{id: req.id, body: body, sess: s, td: &td})
			}
		}
		return writeReply(w, replyFrame{id: req.id, body: okPlain(), sess: s, td: &td})
	}
	return writeReply(w, replyFrame{id: req.id, body: plainFailBody("protocol", "unknown op: "+req.op), sess: s, td: &td})
}

func handleOpen(sess **session, req *request, tests []TestDef, w io.Writer) error {
	if *sess != nil {
		return writeReply(w, replyFrame{id: req.id, body: plainFailBody("protocol", "the trial is already open"), sess: *sess, td: &tests[(*sess).testIdx]})
	}
	if len(req.nodes) != 1 {
		return writeReply(w, replyFrame{id: req.id, body: plainFailBody("unknown-node", fmt.Sprintf("a single-node host holds one node, but open names %d", len(req.nodes)))})
	}
	node := req.nodes[0]
	idx := -1
	if req.hasTest {
		for i, t := range tests {
			if t.Info.ID == req.test {
				idx = i
				break
			}
		}
		if idx < 0 {
			names := make([]string, len(tests))
			for i, t := range tests {
				names[i] = t.Info.ID
			}
			msg := fmt.Sprintf("no test named '%s' (this host serves: %s)", req.test, strings.Join(names, ", "))
			return writeReply(w, replyFrame{id: req.id, body: plainFailBody("protocol", msg)})
		}
	} else if len(tests) == 1 {
		idx = 0
	} else {
		names := make([]string, len(tests))
		for i, t := range tests {
			names[i] = t.Info.ID
		}
		msg := fmt.Sprintf("the host serves %d tests: open must name one with 'test' (%s)", len(tests), strings.Join(names, ", "))
		return writeReply(w, replyFrame{id: req.id, body: plainFailBody("protocol", msg)})
	}
	td := tests[idx]
	ctx := Ctx{Seed: req.seed, Bug: req.bug, NowNs: req.nowNs, Test: td.Info.ID, Services: req.urls, DataDir: req.dataDir, SharedDir: req.sharedDir, RecordDir: req.recordDir, HasShared: req.hasShared, HasRecord: req.hasRecord}
	var app any
	var openErr error
	if td.Open != nil {
		app, openErr = callOpen(td, ctx)
	}
	if openErr != nil {
		return writeReply(w, replyFrame{id: req.id, body: failFromErr(openErr)})
	}
	var state any
	if td.NewState != nil {
		state = callAny(td.NewState)
	}
	world := &World{State: state, Step: 0, Ctx: ctx, App: app, Services: req.urls}
	s := &session{testIdx: idx, node: node, nowNs: req.nowNs, world: world, ctx: ctx}
	if td.Check != nil {
		if err := callErr(func() error { return td.Check(world) }); err != nil {
			if td.Close != nil {
				_ = callErr(func() error { return td.Close(app) })
			}
			return writeReply(w, replyFrame{id: req.id, body: failFromErr(err)})
		}
	}
	*sess = s
	return writeReply(w, replyFrame{id: req.id, body: okPlain(), sess: s, td: &td})
}

func handleAct(s *session, req *request, tests []TestDef, w io.Writer) error {
	td := tests[s.testIdx]
	calls, rerr := runtimeCalls(req.schedulesRaw)
	if rerr != nil {
		return writeReply(w, replyFrame{id: req.id, body: plainFailBody("protocol", rerr.Error()), sess: s, td: &td})
	}
	concurrency := td.Info.Concurrency
	if calls > 1 && concurrency < 2 {
		return writeReply(w, replyFrame{id: req.id, body: plainFailBody("protocol", "host doesn't support concurrent rounds"), sess: s, td: &td})
	}
	if calls > 1 && calls > concurrency {
		return writeReply(w, replyFrame{id: req.id, body: plainFailBody("protocol", fmt.Sprintf("a round of %d acts exceeds test %q's concurrency: %d", calls, td.Info.ID, concurrency)), sess: s, td: &td})
	}
	touchNow(s, req.nowNs)
	if calls > 1 || len(s.round) > 0 {
		if len(s.round) == 0 {
			s.roundExpected = calls
			if s.roundExpected < 1 {
				s.roundExpected = 1
			}
		}
		s.round = append(s.round, queuedAct{id: req.id, action: req.action, nowNs: req.nowNs})
		if len(s.round) >= s.roundExpected {
			return flushRound(s, tests, w)
		}
		return nil
	}
	return runSingleAct(s, req.id, req.action, tests, w)
}

func runSingleAct(s *session, id uint64, action Raw, tests []TestDef, w io.Writer) error {
	td := tests[s.testIdx]
	step, _ := s.beginStep()
	s.world.Step = step
	before := s.world.sentCount()
	result, actErr := callAct(td, s.world, action)
	if actErr != nil {
		return writeReply(w, replyFrame{id: id, body: failFromErr(actErr), sess: s, td: &td})
	}
	if result == nil {
		result = Raw("null")
	}
	newSends := s.world.sentsSince(before)
	switch {
	case len(newSends) == 0:
		s.pendingReplies = append(s.pendingReplies, pendingReply{sent: s.world.synthSent(s.node, action, step), reply: result})
	case len(newSends) == 1:
		s.pendingReplies = append(s.pendingReplies, pendingReply{sent: newSends[0], reply: result})
	default:
		for _, sn := range newSends {
			s.pendingReplies = append(s.pendingReplies, pendingReply{sent: sn, reply: Raw("null")})
		}
		result = Raw("null")
	}
	return writeReply(w, replyFrame{id: id, body: okResult(result), sess: s, td: &td})
}

func flushRound(s *session, tests []TestDef, w io.Writer) error {
	if len(s.round) == 0 {
		return nil
	}
	acts := s.round
	s.round = nil
	s.roundExpected = 0
	td := tests[s.testIdx]
	var maxNow uint64
	for _, a := range acts {
		if a.nowNs > maxNow {
			maxNow = a.nowNs
		}
	}
	touchNow(s, maxNow)
	step, _ := s.beginStep()
	s.world.Step = step
	actions := make([]Raw, len(acts))
	for i, a := range acts {
		actions[i] = a.action
	}
	before := s.world.sentCount()
	var results []Raw
	var roundErr error
	if td.Round != nil {
		results, roundErr = callRound(td, s.world, actions)
	} else {
		results = make([]Raw, len(actions))
		for i, a := range actions {
			r, err := callAct(td, s.world, a)
			if err != nil {
				roundErr = err
				break
			}
			if r == nil {
				r = Raw("null")
			}
			results[i] = r
		}
	}
	if roundErr != nil {
		for _, a := range acts {
			if err := writeReply(w, replyFrame{id: a.id, body: failFromErr(roundErr), sess: s, td: &td}); err != nil {
				return err
			}
		}
		return nil
	}
	if len(results) != len(acts) {
		msg := fmt.Sprintf("the round returned %d replies for %d actions", len(results), len(acts))
		for _, a := range acts {
			if err := writeReply(w, replyFrame{id: a.id, body: plainFailBody("defect", msg), sess: s, td: &td}); err != nil {
				return err
			}
		}
		return nil
	}
	newSends := s.world.sentsSince(before)
	if len(newSends) == 0 {
		for i, a := range acts {
			res := results[i]
			if res == nil {
				res = Raw("null")
			}
			s.pendingReplies = append(s.pendingReplies, pendingReply{sent: s.world.synthSent(s.node, a.action, step), reply: res})
		}
	} else {
		for _, sn := range newSends {
			s.pendingReplies = append(s.pendingReplies, pendingReply{sent: sn, reply: Raw("null")})
		}
	}
	for i, a := range acts {
		res := results[i]
		if res == nil {
			res = Raw("null")
		}
		if err := writeReply(w, replyFrame{id: a.id, body: okResult(res), sess: s, td: &td}); err != nil {
			return err
		}
	}
	return nil
}

func settleSnapshot(s *session, td TestDef) Raw {
	if td.Observe != nil {
		if r := callRaw(func() Raw { return td.Observe(s.world.App, s.world.Ctx) }); r != nil {
			return r
		}
		return Raw("null")
	}
	if s.world.Snapshot != nil {
		return s.world.Snapshot
	}
	return Raw("null")
}

type replyBody struct {
	ok         bool
	result     Raw
	hasResult  bool
	pending    bool
	errKind    string
	errMessage string
	errStack   string
	errFailure *Failure
}

func okPlain() replyBody { return replyBody{ok: true} }

func okResult(r Raw) replyBody {
	if r == nil {
		r = Raw("null")
	}
	return replyBody{ok: true, result: r, hasResult: true}
}

func plainFailBody(kind, msg string) replyBody {
	return replyBody{ok: false, errKind: kind, errMessage: msg}
}

func failFromErr(err error) replyBody {
	var f *Failure
	if errors.As(err, &f) && f != nil {
		return replyBody{ok: false, errKind: "assert", errMessage: f.Error(), errFailure: f}
	}
	return replyBody{ok: false, errKind: "defect", errMessage: err.Error(), errStack: string(debug.Stack())}
}

func prefixReplyFailure(rep replyBody, sent Sent) replyBody {
	tag := actionTag(sent.Action)
	if tag == "" {
		tag = sent.Host
	}
	prefix := fmt.Sprintf("reply to %s/%s (sent in step %d): ", sent.Host, tag, sent.Step)
	if rep.errFailure != nil {
		f := *rep.errFailure
		if f.Name == "" {
			f.Name = tag
		}
		f.Message = prefix + f.Message
		rep.errFailure = &f
		rep.errMessage = f.Error()
		return rep
	}
	rep.errMessage = prefix + rep.errMessage
	return rep
}

type replyFrame struct {
	id   uint64
	body replyBody
	sess *session
	td   *TestDef
}

func describeReply(id uint64, tests []TestDef) replyFrame {
	infos := make([]Raw, len(tests))
	for i, t := range tests {
		infos[i] = testInfoJSON(t)
	}
	result := Raw(`{"tests":[` + joinRaw(infos, ",") + `]}`)
	return replyFrame{id: id, body: okResult(result)}
}

func joinRaw(parts []Raw, sep string) string {
	var sb strings.Builder
	for i, p := range parts {
		if i > 0 {
			sb.WriteString(sep)
		}
		sb.Write(p)
	}
	return sb.String()
}

func choicesResultRaw(choices []Choice) (Raw, error) {
	parts := make([]Raw, len(choices))
	for i, c := range choices {
		r, err := choiceJSON(c)
		if err != nil {
			return nil, err
		}
		parts[i] = r
	}
	return Raw(`{"choices":[` + joinRaw(parts, ",") + `]}`), nil
}

func (fr replyFrame) encode() []byte {
	var sb strings.Builder
	sb.WriteString(`{"v":4`)
	sb.WriteString(fmt.Sprintf(`,"id":%d`, fr.id))
	if fr.body.ok {
		sb.WriteString(`,"ok":true`)
		if fr.body.hasResult {
			sb.WriteString(`,"result":`)
			sb.Write(validateOrNull(fr.body.result))
		}
		if fr.body.pending {
			sb.WriteString(`,"pending":true`)
		}
	} else {
		sb.WriteString(`,"ok":false,"error":`)
		sb.Write(encodeError(fr.body))
	}
	sb.WriteString(`,"idle":true,"out":[],"nextTimerNs":null,"timers":`)
	if fr.sess != nil {
		kb, _ := json.Marshal(fr.sess.node)
		sb.WriteString(`{`)
		sb.Write(kb)
		sb.WriteString(`:null}`)
	} else {
		sb.WriteString(`{}`)
	}
	sb.WriteString(`,"events":[],"done":[],"decisions":{"platform":{"decisions":[],"forced":0},"runtime":{"decisions":[],"forced":0}},"nodes":[]`)
	if fr.sess != nil {
		sb.WriteString(`,"nowNs":`)
		nb, _ := json.Marshal(decStr(fr.sess.nowNs))
		sb.Write(nb)
		if state := stateRaw(fr.sess, fr.td); state != nil {
			sb.WriteString(`,"state":`)
			sb.Write(state)
		}
	}
	sb.WriteString("}\n")
	return []byte(sb.String())
}

func validateOrNull(r Raw) Raw {
	if r == nil {
		return Raw("null")
	}
	if err := validateRaw(r); err != nil {
		return Raw("null")
	}
	return r
}

func encodeError(b replyBody) Raw {
	var sb strings.Builder
	sb.WriteString(`{"kind":`)
	kb, _ := json.Marshal(b.errKind)
	sb.Write(kb)
	sb.WriteString(`,"message":`)
	mb, _ := json.Marshal(b.errMessage)
	sb.Write(mb)
	if b.errStack != "" {
		sv, _ := json.Marshal(b.errStack)
		sb.WriteString(`,"stack":`)
		sb.Write(sv)
	}
	if b.errKind == "assert" && b.errFailure != nil {
		sb.WriteString(`,"failure":`)
		sb.Write(encodeFailure(b.errFailure))
	}
	sb.WriteString(`}`)
	return Raw(sb.String())
}

func encodeFailure(f *Failure) Raw {
	var sb strings.Builder
	sb.WriteByte('{')
	first := true
	field := func(k string, v Raw) {
		if !first {
			sb.WriteByte(',')
		}
		first = false
		kb, _ := json.Marshal(k)
		sb.Write(kb)
		sb.WriteByte(':')
		sb.Write(v)
	}
	if f.Name != "" {
		nb, _ := json.Marshal(f.Name)
		field("name", nb)
	}
	mb, _ := json.Marshal(f.Message)
	field("message", mb)
	if f.Expected != nil {
		field("expected", validateOrNull(f.Expected))
	}
	if f.Observed != nil {
		field("observed", validateOrNull(f.Observed))
	}
	if f.Pattern != nil {
		field("pattern", validateOrNull(f.Pattern))
	}
	if f.KnownBug {
		field("knownBug", Raw("true"))
	}
	if f.Issue != "" {
		ib, _ := json.Marshal(f.Issue)
		field("issue", ib)
	}
	sb.WriteByte('}')
	return Raw(sb.String())
}

func stateRaw(sess *session, td *TestDef) Raw {
	if sess == nil || td == nil || td.NewState == nil {
		return nil
	}
	if sess.world.State == nil {
		return nil
	}
	b, err := json.Marshal(sess.world.State)
	if err != nil {
		return nil
	}
	if err := validateRaw(b); err != nil {
		return nil
	}
	return b
}

func writeReply(w io.Writer, fr replyFrame) error {
	return writeFrame(w, fr.encode())
}

func callErr(f func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	return f()
}

func callAny(f func() any) (v any) {
	defer func() {
		if r := recover(); r != nil {
			v = nil
		}
	}()
	return f()
}

func callRaw(f func() Raw) (v Raw) {
	defer func() {
		if r := recover(); r != nil {
			v = nil
		}
	}()
	return f()
}

func callOpen(td TestDef, ctx Ctx) (app any, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
			app = nil
		}
	}()
	return td.Open(ctx)
}

func callChoices(td TestDef, w *World) (choices []Choice, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	if td.Choices == nil {
		return []Choice{}, nil
	}
	return td.Choices(w)
}

func callAct(td TestDef, w *World, a Raw) (res Raw, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	if td.Act == nil {
		return Raw("null"), nil
	}
	return td.Act(w, a)
}

func callReply(td TestDef, w *World, p pendingReply) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	if td.Reply == nil {
		return nil
	}
	return td.Reply(w, p.sent, p.reply)
}

func callRound(td TestDef, w *World, actions []Raw) (res []Raw, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	return td.Round(w, actions)
}
