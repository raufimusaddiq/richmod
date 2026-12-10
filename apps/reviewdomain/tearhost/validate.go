package tearhost

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

func validateRaw(raw Raw) error {
	if len(raw) == 0 {
		return nil
	}
	s := string(raw)
	if err := checkDupKeys(s); err != nil {
		return err
	}
	var v any
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return fmt.Errorf("invalid JSON value: %v", err)
	}
	return validateValue(v, "$")
}

func validateValue(v any, path string) error {
	switch t := v.(type) {
	case json.Number:
		f, err := t.Float64()
		if err != nil {
			return fmt.Errorf("%s: non-finite number is not valid protocol JSON", path)
		}
		if f == 0 && strings.HasPrefix(t.String(), "-") {
			return fmt.Errorf("%s: negative zero (-0) is not preserved across JSON", path)
		}
	case map[string]any:
		for k, val := range t {
			if k == "__proto__" {
				return fmt.Errorf("%s.%s: '__proto__' key is forbidden in protocol values", path, k)
			}
			if err := validateValue(val, path+"."+k); err != nil {
				return err
			}
		}
	case []any:
		for i, val := range t {
			if err := validateValue(val, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	}
	return nil
}

type dupScanner struct {
	b []byte
	p int
}

func checkDupKeys(text string) error {
	s := &dupScanner{b: []byte(text)}
	return s.scan("$")
}

func (s *dupScanner) skipWS() {
	for s.p < len(s.b) && (s.b[s.p] == ' ' || s.b[s.p] == '\t' || s.b[s.p] == '\n' || s.b[s.p] == '\r') {
		s.p++
	}
}

func (s *dupScanner) parseString() (string, error) {
	if s.p >= len(s.b) || s.b[s.p] != '"' {
		return "", fmt.Errorf("invalid JSON string")
	}
	start := s.p
	s.p++
	for s.p < len(s.b) {
		c := s.b[s.p]
		s.p++
		if c == '\\' {
			if s.p >= len(s.b) {
				return "", fmt.Errorf("unterminated JSON string escape")
			}
			s.p++
		} else if c == '"' {
			var out string
			if err := json.Unmarshal(s.b[start:s.p], &out); err != nil {
				return "", fmt.Errorf("invalid JSON string: %v", err)
			}
			return out, nil
		}
	}
	return "", fmt.Errorf("unterminated JSON string")
}

func (s *dupScanner) scan(path string) error {
	s.skipWS()
	if s.p >= len(s.b) {
		return fmt.Errorf("unexpected end of JSON value")
	}
	switch s.b[s.p] {
	case '{':
		s.p++
		s.skipWS()
		seen := map[string]bool{}
		if s.p < len(s.b) && s.b[s.p] == '}' {
			s.p++
			return nil
		}
		for {
			s.skipWS()
			key, err := s.parseString()
			if err != nil {
				return err
			}
			if seen[key] {
				return fmt.Errorf("%s.%s: duplicate JSON object key", path, key)
			}
			seen[key] = true
			s.skipWS()
			if s.p >= len(s.b) || s.b[s.p] != ':' {
				return fmt.Errorf("expected ':' in JSON object")
			}
			s.p++
			if err := s.scan(path + "." + key); err != nil {
				return err
			}
			s.skipWS()
			if s.p >= len(s.b) {
				return fmt.Errorf("expected ',' or '}' in JSON object")
			}
			if s.b[s.p] == ',' {
				s.p++
				continue
			}
			if s.b[s.p] == '}' {
				s.p++
				return nil
			}
			return fmt.Errorf("expected ',' or '}' in JSON object")
		}
	case '[':
		s.p++
		s.skipWS()
		if s.p < len(s.b) && s.b[s.p] == ']' {
			s.p++
			return nil
		}
		idx := 0
		for {
			if err := s.scan(fmt.Sprintf("%s[%d]", path, idx)); err != nil {
				return err
			}
			idx++
			s.skipWS()
			if s.p >= len(s.b) {
				return fmt.Errorf("expected ',' or ']' in JSON array")
			}
			if s.b[s.p] == ',' {
				s.p++
				continue
			}
			if s.b[s.p] == ']' {
				s.p++
				return nil
			}
			return fmt.Errorf("expected ',' or ']' in JSON array")
		}
	case '"':
		_, err := s.parseString()
		return err
	default:
		for s.p < len(s.b) {
			c := s.b[s.p]
			if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == ',' || c == '}' || c == ']' {
				break
			}
			s.p++
		}
		return nil
	}
}

func jsonDepth(raw []byte) int {
	depth := 0
	max := 0
	inStr := false
	esc := false
	for _, c := range raw {
		if inStr {
			if esc {
				esc = false
			} else if c == '\\' {
				esc = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case '{', '[':
			depth++
			if depth > max {
				max = depth
			}
		case '}', ']':
			depth--
		}
	}
	return max
}

func parseDec(s string) (uint64, error) {
	if s == "" {
		return 0, fmt.Errorf("%q must be a decimal u64 string", s)
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, fmt.Errorf("%q must be a decimal u64 string", s)
		}
	}
	if len(s) > 1 && s[0] == '0' {
		return 0, fmt.Errorf("%q must be a decimal u64 string", s)
	}
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q must fit in 64 bits", s)
	}
	return v, nil
}

func decStr(v uint64) string { return strconv.FormatUint(v, 10) }

func replyIDOf(line []byte) (uint64, bool) {
	var probe struct {
		ID uint64 `json:"id"`
	}
	if json.Unmarshal(line, &probe) != nil {
		return 0, false
	}
	return probe.ID, true
}
