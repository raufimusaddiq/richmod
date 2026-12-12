package auth

import (
	"context"
	"encoding/json"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func jsonUnmarshal(raw tearhost.Raw, v any) error { return json.Unmarshal(raw, v) }

func jsonMarshal(v any) (tearhost.Raw, error) {
	b, err := json.Marshal(v)
	return tearhost.Raw(b), err
}

func backgroundCtx() context.Context { return context.Background() }
