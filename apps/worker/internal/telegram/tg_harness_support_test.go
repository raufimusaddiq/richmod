package telegram

import (
	"fmt"
	"sync"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type tg5Fail struct{ msg string }

func (e tg5Fail) Error() string { return e.msg }

func tg5Chk(err error) {
	if err != nil {
		panic(tg5Fail{err.Error()})
	}
}

func tgGenInt(n int) *int { return &n }

func tgGenAny(values []string) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}

func tg5Shim(fn func(t *testing.T)) {
	tt := &testing.T{}
	done := make(chan any, 1)
	go func() {
		defer func() { done <- recover() }()
		fn(tt)
	}()
	if r := <-done; r != nil {
		panic(r)
	}
	if tt.Failed() {
		panic(tg5Fail{"subtest failed (see testing output)"})
	}
}

func tgParallelRound(act func(*tearhost.World, tearhost.Raw) (tearhost.Raw, error)) func(*tearhost.World, []tearhost.Raw) ([]tearhost.Raw, error) {
	return func(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
		results := make([]tearhost.Raw, len(raws))
		errs := make([]error, len(raws))
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i, raw := range raws {
			wg.Add(1)
			go func(i int, raw tearhost.Raw) {
				defer wg.Done()
				<-start
				defer func() {
					if r := recover(); r != nil {
						switch v := r.(type) {
						case *tearhost.Failure:
							errs[i] = v
						case tg5Fail:
							errs[i] = tearhost.Assert("harness-step", v.msg)
						default:
							errs[i] = fmt.Errorf("%v", r)
						}
					}
				}()
				results[i], errs[i] = act(w, raw)
			}(i, raw)
		}
		close(start)
		wg.Wait()
		for _, err := range errs {
			if err != nil {
				return nil, err
			}
		}
		return results, nil
	}
}
