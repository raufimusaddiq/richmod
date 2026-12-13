package telegram

import (
	"testing"
)

type tg5Fail struct{ msg string }

func (e tg5Fail) Error() string { return e.msg }

func tg5Chk(err error) {
	if err != nil {
		panic(tg5Fail{err.Error()})
	}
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
