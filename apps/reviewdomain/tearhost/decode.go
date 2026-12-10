package tearhost

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

func decodeRequest(frame []byte) (*request, error) {
	trimmed := bytes.TrimSpace(frame)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, fmt.Errorf("frame is not a JSON object")
	}
	if jsonDepth(trimmed) > maxDepth {
		return nil, fmt.Errorf("frame too deep: exceeds %d", maxDepth)
	}
	if err := checkDupKeys(string(trimmed)); err != nil {
		return nil, err
	}
	if err := validateValueLoose(trimmed); err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &fields); err != nil {
		return nil, fmt.Errorf("invalid request: %v", err)
	}
	req := &request{fields: fields, raw: append([]byte(nil), trimmed...)}
	vRaw, ok := fields["v"]
	if !ok {
		return nil, fmt.Errorf("missing field 'v'")
	}
	dec1 := json.NewDecoder(bytes.NewReader(vRaw))
	dec1.UseNumber()
	var vv any
	if err := dec1.Decode(&vv); err != nil {
		return nil, fmt.Errorf("invalid 'v'")
	}
	if n, ok2 := vv.(json.Number); ok2 {
		iv, err := n.Int64()
		if err != nil || iv != 4 {
			return nil, fmt.Errorf("unsupported protocol version: %s (expected 4)", n.String())
		}
	} else {
		return nil, fmt.Errorf("unsupported protocol version: %s (expected 4)", string(vRaw))
	}
	idRaw, ok := fields["id"]
	if !ok {
		return nil, fmt.Errorf("missing field 'id'")
	}
	var idVal any
	dec2 := json.NewDecoder(bytes.NewReader(idRaw))
	dec2.UseNumber()
	if err := dec2.Decode(&idVal); err != nil {
		return nil, fmt.Errorf("invalid 'id'")
	}
	idNum, ok2 := idVal.(json.Number)
	if !ok2 {
		return nil, fmt.Errorf("invalid 'id'")
	}
	idInt, err := idNum.Int64()
	if err != nil || idInt < 0 || uint64(idInt) > (1<<53)-1 {
		return nil, fmt.Errorf("id %s is past 2^53 - 1, which a JavaScript host can't read", idNum.String())
	}
	req.id = uint64(idInt)
	opRaw, ok := fields["op"]
	if !ok {
		return nil, fmt.Errorf("missing field 'op'")
	}
	var op string
	if err := json.Unmarshal(opRaw, &op); err != nil {
		return nil, fmt.Errorf("invalid 'op'")
	}
	req.op = op
	allowedByOp := map[string][]string{
		"describe": {},
		"close":    {},
		"open":     {"seed", "nowNs", "nodes", "urls", "dataDir", "bug", "restart", "sharedDir", "recordDir", "test"},
		"act":      {"node", "nowNs", "action", "schedules"},
		"turn":     {"node", "nowNs", "deliver", "timers", "schedules"},
		"settle":   {"node", "nowNs"},
		"evict":    {"node", "nowNs"},
		"choices":  {"nowNs", "calls"},
		"check":    {"nowNs", "calls"},
		"reply":    {"node", "nowNs", "calls"},
	}
	allowed, known := allowedByOp[op]
	if !known {
		return nil, fmt.Errorf("unknown op: %s", op)
	}
	allowedSet := map[string]bool{"v": true, "id": true, "op": true}
	for _, a := range allowed {
		allowedSet[a] = true
	}
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !allowedSet[k] {
			return nil, fmt.Errorf("%s request: unknown field '%s'", op, k)
		}
	}
	has := func(k string) bool { _, ok := fields[k]; return ok }
	need := func(k string) error {
		if !has(k) {
			return fmt.Errorf("%s request: missing field '%s'", op, k)
		}
		return nil
	}
	strField := func(k string) (string, error) {
		var s string
		if err := json.Unmarshal(fields[k], &s); err != nil {
			return "", fmt.Errorf("%s request: field '%s' must be a string", op, k)
		}
		return s, nil
	}
	decField := func(k string) (uint64, error) {
		s, err := strField(k)
		if err != nil {
			return 0, err
		}
		v2, err := parseDec(s)
		if err != nil {
			return 0, fmt.Errorf("%s request: field '%s': %v", op, k, err)
		}
		return v2, nil
	}
	nodeField := func() error {
		if err := need("node"); err != nil {
			return err
		}
		s, err := strField("node")
		if err != nil {
			return err
		}
		if s == "" {
			return fmt.Errorf("%s request: 'node' must not be empty", op)
		}
		req.node = s
		return nil
	}
	schedulesField := func() error {
		if err := need("schedules"); err != nil {
			return err
		}
		raw := fields["schedules"]
		if err := validateSchedules(raw); err != nil {
			return err
		}
		req.schedulesRaw = append(Raw(nil), raw...)
		return nil
	}
	callsField := func() error {
		if err := need("calls"); err != nil {
			return err
		}
		calls, err := decodeCalls(fields["calls"])
		if err != nil {
			return err
		}
		req.calls = calls
		req.callsN = len(calls)
		return nil
	}
	switch op {
	case "describe", "close":
	case "open":
		for _, k := range []string{"seed", "nodes", "urls", "dataDir", "bug", "restart"} {
			if err := need(k); err != nil {
				return nil, err
			}
		}
		seed, err := decField("seed")
		if err != nil {
			return nil, err
		}
		req.seed = seed
		if err := need("nowNs"); err != nil {
			return nil, err
		}
		nowNs, err := decField("nowNs")
		if err != nil {
			return nil, err
		}
		req.nowNs = nowNs
		var nodes []string
		if err := json.Unmarshal(fields["nodes"], &nodes); err != nil {
			return nil, fmt.Errorf("open request: field 'nodes' must be an array of strings")
		}
		seen := map[string]bool{}
		for _, n := range nodes {
			if seen[n] {
				return nil, fmt.Errorf("open request: 'nodes' has duplicates")
			}
			seen[n] = true
		}
		req.nodes = nodes
		var urls map[string]string
		if err := json.Unmarshal(fields["urls"], &urls); err != nil {
			return nil, fmt.Errorf("open request: field 'urls' must be an object of strings")
		}
		req.urls = urls
		dd, err := strField("dataDir")
		if err != nil {
			return nil, err
		}
		req.dataDir = dd
		if has("sharedDir") {
			s2, err := strField("sharedDir")
			if err != nil {
				return nil, err
			}
			req.sharedDir = s2
			req.hasShared = true
		}
		if has("recordDir") {
			s2, err := strField("recordDir")
			if err != nil {
				return nil, err
			}
			req.recordDir = s2
			req.hasRecord = true
		}
		if has("test") {
			s2, err := strField("test")
			if err != nil {
				return nil, err
			}
			if s2 == "" {
				return nil, fmt.Errorf("open request: 'test' must not be empty")
			}
			req.test = s2
			req.hasTest = true
		}
		bugRaw := strings.TrimSpace(string(fields["bug"]))
		if bugRaw == "null" {
			req.bug = nil
		} else {
			var b string
			if err := json.Unmarshal(fields["bug"], &b); err != nil {
				return nil, fmt.Errorf("open request: field 'bug' must be a string or null")
			}
			req.bug = &b
		}
		var restart bool
		if err := json.Unmarshal(fields["restart"], &restart); err != nil {
			return nil, fmt.Errorf("open request: field 'restart' must be a boolean")
		}
		req.restart = restart
	case "act":
		if err := nodeField(); err != nil {
			return nil, err
		}
		if err := need("nowNs"); err != nil {
			return nil, err
		}
		nowNs, err := decField("nowNs")
		if err != nil {
			return nil, err
		}
		req.nowNs = nowNs
		if err := need("action"); err != nil {
			return nil, err
		}
		raw := append(Raw(nil), fields["action"]...)
		if err := validateRaw(raw); err != nil {
			return nil, err
		}
		req.action = raw
		if err := schedulesField(); err != nil {
			return nil, err
		}
	case "turn":
		if err := nodeField(); err != nil {
			return nil, err
		}
		if err := need("nowNs"); err != nil {
			return nil, err
		}
		nowNs, err := decField("nowNs")
		if err != nil {
			return nil, err
		}
		req.nowNs = nowNs
		hasDeliver := has("deliver")
		hasTimers := has("timers")
		if hasDeliver && hasTimers {
			return nil, fmt.Errorf("turn request: a turn has exactly one of 'deliver' or 'timers'")
		}
		if !hasDeliver && !hasTimers {
			return nil, fmt.Errorf("turn request: a turn has exactly one of 'deliver' or 'timers'")
		}
		if hasTimers {
			var tb bool
			if err := json.Unmarshal(fields["timers"], &tb); err != nil {
				return nil, fmt.Errorf("turn request: 'timers' must be true")
			}
			if !tb {
				return nil, fmt.Errorf("turn request: 'timers' must be true")
			}
			req.timers = true
			req.hasTimers = true
		}
		if hasDeliver {
			raw := append(Raw(nil), fields["deliver"]...)
			if err := validateRaw(raw); err != nil {
				return nil, err
			}
			req.deliver = raw
			req.hasDeliver = true
		}
		if err := schedulesField(); err != nil {
			return nil, err
		}
	case "settle", "evict":
		if err := nodeField(); err != nil {
			return nil, err
		}
		if err := need("nowNs"); err != nil {
			return nil, err
		}
		nowNs, err := decField("nowNs")
		if err != nil {
			return nil, err
		}
		req.nowNs = nowNs
	case "choices", "check":
		if err := need("nowNs"); err != nil {
			return nil, err
		}
		nowNs, err := decField("nowNs")
		if err != nil {
			return nil, err
		}
		req.nowNs = nowNs
		if err := callsField(); err != nil {
			return nil, err
		}
	case "reply":
		if err := nodeField(); err != nil {
			return nil, err
		}
		if err := need("nowNs"); err != nil {
			return nil, err
		}
		nowNs, err := decField("nowNs")
		if err != nil {
			return nil, err
		}
		req.nowNs = nowNs
		if err := callsField(); err != nil {
			return nil, err
		}
	}
	return req, nil
}

func validateValueLoose(raw []byte) error {
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return fmt.Errorf("invalid JSON: %v", err)
	}
	return validateValue(v, "$")
}

func validateSchedules(raw Raw) error {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return fmt.Errorf("schedules must be an object")
	}
	for k, v := range m {
		if k != "platform" && k != "runtime" && k != "db" {
			return fmt.Errorf("schedules: unknown field '%s'", k)
		}
		if err := validateSchedule(v, "schedules."+k); err != nil {
			return err
		}
	}
	return nil
}

func validateSchedule(raw Raw, field string) error {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return fmt.Errorf("%s must be an object", field)
	}
	hasStrat := false
	hasReplay := false
	for k := range m {
		switch k {
		case "strategy", "seed", "depth", "points", "calls":
			if k == "strategy" {
				hasStrat = true
			}
		case "replay":
			hasReplay = true
		default:
			return fmt.Errorf("%s: unknown field '%s'", field, k)
		}
	}
	if hasStrat && hasReplay {
		return fmt.Errorf("%s has both 'strategy' and 'replay'", field)
	}
	if !hasStrat && !hasReplay {
		return fmt.Errorf("%s needs 'strategy' or 'replay'", field)
	}
	atLeastOne := func(k string) error {
		if raw2, ok := m[k]; ok {
			var n int64
			if json.Unmarshal(raw2, &n) != nil || n < 1 {
				return fmt.Errorf("'%s.%s' must be at least 1", field, k)
			}
		}
		return nil
	}
	if err := atLeastOne("calls"); err != nil {
		return err
	}
	if hasStrat {
		var strat string
		if json.Unmarshal(m["strategy"], &strat) != nil || (strat != "random" && strat != "pct") {
			return fmt.Errorf("%s: 'strategy' must be 'random' or 'pct'", field)
		}
		seedRaw, ok := m["seed"]
		if !ok {
			return fmt.Errorf("%s: missing field 'seed'", field)
		}
		var seedStr string
		if json.Unmarshal(seedRaw, &seedStr) != nil {
			return fmt.Errorf("%s: 'seed' must be a canonical decimal u64 string", field)
		}
		if _, err := parseDec(seedStr); err != nil {
			return fmt.Errorf("%s: 'seed' must be a canonical decimal u64 string", field)
		}
		if _, ok := m["replay"]; ok {
			return fmt.Errorf("%s has both 'strategy' and 'replay'", field)
		}
		for _, k := range []string{"depth", "points"} {
			if err := atLeastOne(k); err != nil {
				return err
			}
		}
		for k := range m {
			if k != "strategy" && k != "seed" && k != "depth" && k != "points" && k != "calls" {
				return fmt.Errorf("%s: unknown field '%s'", field, k)
			}
		}
	} else {
		var entries []map[string]json.RawMessage
		if json.Unmarshal(m["replay"], &entries) != nil {
			return fmt.Errorf("%s: 'replay' must be an array", field)
		}
		for _, e := range entries {
			for k := range e {
				if k != "at" && k != "pick" && k != "among" && k != "nth" {
					return fmt.Errorf("%s: replay entry unknown field '%s'", field, k)
				}
			}
			if _, ok := e["at"]; !ok {
				return fmt.Errorf("%s: replay entry missing 'at'", field)
			}
			if _, ok := e["pick"]; !ok {
				return fmt.Errorf("%s: replay entry missing 'pick'", field)
			}
			if raw2, ok := e["nth"]; ok {
				var n int64
				if json.Unmarshal(raw2, &n) != nil || n < 1 {
					return fmt.Errorf("'%s.replay.nth' must be at least 1", field)
				}
			}
		}
	}
	return nil
}

func runtimeCalls(schedulesRaw Raw) (int, error) {
	if len(schedulesRaw) == 0 {
		return 1, nil
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(schedulesRaw, &m) != nil {
		return 1, fmt.Errorf("schedules must be an object")
	}
	raw, ok := m["runtime"]
	if !ok {
		return 1, nil
	}
	var sm map[string]json.RawMessage
	if json.Unmarshal(raw, &sm) != nil {
		return 1, nil
	}
	if cRaw, ok := sm["calls"]; ok {
		var n int
		if json.Unmarshal(cRaw, &n) == nil && n >= 1 {
			return n, nil
		}
	}
	return 1, nil
}

func decodeCalls(raw Raw) ([]OpenCall, error) {
	var arr []json.RawMessage
	if json.Unmarshal(raw, &arr) != nil {
		return nil, fmt.Errorf("'calls' must be an array")
	}
	out := make([]OpenCall, 0, len(arr))
	seen := map[string]bool{}
	for i, item := range arr {
		at := fmt.Sprintf("calls[%d]", i)
		var m map[string]json.RawMessage
		if json.Unmarshal(item, &m) != nil {
			return nil, fmt.Errorf("%s must be an object", at)
		}
		for k := range m {
			switch k {
			case "id", "service", "method", "path", "headers", "body", "started":
			default:
				return nil, fmt.Errorf("%s: unknown field '%s'", at, k)
			}
		}
		for _, k := range []string{"id", "service", "method", "path", "headers", "body", "started"} {
			if _, ok := m[k]; !ok {
				return nil, fmt.Errorf("%s: missing field '%s'", at, k)
			}
		}
		getStr := func(k string) (string, error) {
			var s string
			if err := json.Unmarshal(m[k], &s); err != nil {
				return "", fmt.Errorf("%s: field '%s' must be a string", at, k)
			}
			if s == "" {
				return "", fmt.Errorf("%s: an open call's '%s' must not be empty", at, k)
			}
			return s, nil
		}
		id, err := getStr("id")
		if err != nil {
			return nil, err
		}
		if seen[id] {
			return nil, fmt.Errorf("%s: open call id %q is given twice", at, id)
		}
		seen[id] = true
		svc, err := getStr("service")
		if err != nil {
			return nil, err
		}
		method, err := getStr("method")
		if err != nil {
			return nil, err
		}
		path, err := getStr("path")
		if err != nil {
			return nil, err
		}
		body := append(Raw(nil), m["body"]...)
		if err := validateRaw(body); err != nil {
			return nil, err
		}
		var headers map[string]json.RawMessage
		if json.Unmarshal(m["headers"], &headers) != nil {
			return nil, fmt.Errorf("%s: 'headers' must be an object", at)
		}
		hmap := map[string][]string{}
		hone := map[string]string{}
		hraw := map[string]Raw{}
		for hk, hv := range headers {
			if hk == "" {
				return nil, fmt.Errorf("%s: an open call's header name must not be empty", at)
			}
			hraw[hk] = append(Raw(nil), hv...)
			var single string
			if json.Unmarshal(hv, &single) == nil {
				hmap[hk] = []string{single}
				hone[hk] = single
				continue
			}
			var many []string
			if json.Unmarshal(hv, &many) == nil && len(many) >= 2 {
				hmap[hk] = many
				continue
			}
			return nil, fmt.Errorf("%s: header %q must be a string or an array of two or more strings", at, hk)
		}
		var started bool
		if json.Unmarshal(m["started"], &started) != nil {
			return nil, fmt.Errorf("%s: field 'started' must be a boolean", at)
		}
		out = append(out, OpenCall{ID: id, Service: svc, Method: method, Path: path, Headers: hmap, HeaderOne: hone, Body: body, Started: started, RawHeaders: hraw})
	}
	return out, nil
}
