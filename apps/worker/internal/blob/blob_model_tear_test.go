package blob

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type bmApp struct {
	store *Store
	root  string
	refs  []string
}

type bmState struct {
	Seeded bool `json:"seeded"`
}

type bmAction struct {
	Op    string `json:"op"`
	Slot  int    `json:"slot"`
	Kind  string `json:"kind"`
	Valid bool   `json:"valid"`
}

type bmReply struct {
	Op       string `json:"op"`
	Ref      string `json:"ref,omitempty"`
	OK       bool   `json:"ok"`
	Round    bool   `json:"round"`
	Traverse bool   `json:"traverse"`
	Retained bool   `json:"retained"`
	Evicted  bool   `json:"evicted"`
	ConfigOK bool   `json:"config_ok"`
	Kind     string `json:"kind,omitempty"`
}

func init() { RegisterTear(bmDef()) }

func bmDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "blob-model",
			Description: "local round trip exact, refs unique, traversal rejected, local-only never evicts, OSS config all-or-nothing",
			MaxSteps:    10,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return &bmState{} },
		Open:     bmOpen,
		Close:    func(app any) error { return os.RemoveAll(app.(*bmApp).root) },
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"ok": true})
			return b
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			a := w.App.(*bmApp)
			n := len(a.refs)
			maxSlot := 5
			if n > 0 {
				maxSlot = n - 1
			}
			return []tearhost.Choice{
				tearhost.Generated("putread", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("putread")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("normal", "empty", "big")},
				), 3),
				tearhost.Generated("traverse", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("traverse")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("esc", "abs")},
				), 1),
				tearhost.Generated("evict", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("evict")},
					tearhost.GenField{Name: "slot", Gen: tearhost.GInt(0, int64(maxSlot))},
				), 1),
				tearhost.Generated("config", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("config")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("partial")},
				), 1),
				tearhost.Generated("refuniq", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("refuniq")},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := bmRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: bmRound,
		Check: bmCheck,
	}
}

func bmOpen(ctx tearhost.Ctx) (any, error) {
	root, err := os.MkdirTemp("", "blob-model-*")
	if err != nil {
		return nil, err
	}
	store, err := NewLocal(root)
	if err != nil {
		os.RemoveAll(root)
		return nil, err
	}
	ref, err := store.Ref("household-1", ".png")
	if err != nil {
		os.RemoveAll(root)
		return nil, err
	}
	if err := store.Put(context.Background(), ref, []byte("image"), "image/png"); err != nil {
		os.RemoveAll(root)
		return nil, err
	}
	return &bmApp{store: store, root: root, refs: []string{ref}}, nil
}

func bmRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*bmApp)
	acts := make([]bmAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]bmReply, len(raws))
	for i, act := range acts {
		replies[i] = bmDo(a, act)
	}
	for i, act := range acts {
		if err := bmJudge(a, act, replies[i]); err != nil {
			return nil, err
		}
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func bmDo(a *bmApp, act bmAction) bmReply {
	bg := context.Background()
	switch act.Op {
	case "putread":
		ref, err := a.store.Ref("household-"+act.Kind, ".png")
		if err != nil {
			return bmReply{Op: act.Op, Kind: act.Kind}
		}
		var content []byte
		switch act.Kind {
		case "empty":
			content = []byte{}
		case "big":
			content = []byte(strings.Repeat("x", 1024))
		default:
			content = []byte("image-" + ref)
		}
		if err := a.store.Put(bg, ref, content, "image/png"); err != nil {
			return bmReply{Op: act.Op, Ref: ref, Kind: act.Kind}
		}
		a.refs = append(a.refs, ref)
		raw, err := a.store.Read(bg, ref)
		ok := err == nil && string(raw) == string(content)
		if act.Kind == "empty" {
			ok = err != nil
		}
		return bmReply{Op: act.Op, Ref: ref, OK: err == nil, Round: ok, Kind: act.Kind}
	case "traverse":
		refs := []string{"../outside", "../../etc/passwd", "/etc/passwd", "a/../../outside"}
		bad := false
		for _, r := range refs {
			if _, err := a.store.Read(bg, r); err == nil {
				bad = true
			}
			if err := a.store.Put(bg, r, []byte("x"), "text/plain"); err == nil {
				bad = true
			}
		}
		return bmReply{Op: act.Op, Traverse: bad, Kind: act.Kind}
	case "evict":
		if act.Slot < 0 || act.Slot >= len(a.refs) {
			return bmReply{Op: act.Op}
		}
		ref := a.refs[act.Slot]
		_ = a.store.EvictLocal(ref)
		_, statErr := os.Stat(filepath.Join(a.store.root, filepath.FromSlash(ref)))
		retained := statErr == nil
		return bmReply{Op: act.Op, Ref: ref, Retained: retained, Evicted: !retained, Kind: act.Kind}
	case "evictoss":
		if act.Slot < 0 || act.Slot >= len(a.refs) {
			return bmReply{Op: act.Op}
		}
		ref := a.refs[act.Slot]
		client, err := minio.New("example.invalid", &minio.Options{Creds: credentials.NewStaticV4("a", "b", "")})
		if err != nil {
			return bmReply{Op: act.Op}
		}
		old := a.store.client
		a.store.client = client
		_ = a.store.EvictLocal(ref)
		a.store.client = old
		_, statErr := os.Stat(filepath.Join(a.store.root, filepath.FromSlash(ref)))
		return bmReply{Op: act.Op, Ref: ref, Evicted: os.IsNotExist(statErr), Retained: statErr == nil, Kind: act.Kind}
	case "config":
		client, err := minio.New("example.invalid", &minio.Options{Creds: credentials.NewStaticV4("a", "b", "")})
		_ = client
		_ = err
		os.Setenv("OSS_ENDPOINT", "https://example.invalid")
		os.Setenv("OSS_ACCESS_KEY", "")
		os.Setenv("OSS_SECRET_KEY", "")
		os.Setenv("OSS_BUCKET", "")
		_, err2 := NewFromEnv(a.root)
		return bmReply{Op: act.Op, ConfigOK: err2 != nil, Kind: act.Kind}
	case "refuniq":
		r1, _ := a.store.Ref("hh", ".png")
		r2, _ := a.store.Ref("hh", ".png")
		return bmReply{Op: act.Op, OK: r1 != r2 && strings.HasPrefix(r1, "hh/"), Kind: act.Kind, Ref: r1}
	}
	return bmReply{Op: act.Op}
}

func bmJudge(a *bmApp, act bmAction, r bmReply) error {
	switch act.Op {
	case "putread":
		if act.Kind != "empty" && !r.Round {
			return tearhost.Assert("roundtrip-exact", fmt.Sprintf("kind=%s ref=%s ok=%v round=%v", act.Kind, r.Ref, r.OK, r.Round))
		}
	case "traverse":
		if r.Traverse {
			return tearhost.Assert("traversal-rejected", "escaping ref accepted")
		}
	case "evict":
		if !r.Retained {
			return tearhost.Assert("local-evidence-retained", fmt.Sprintf("local-only evicted %s", r.Ref))
		}
	case "evictoss":
		if !r.Evicted {
			return tearhost.Assert("oss-evicts-local", fmt.Sprintf("oss store kept %s", r.Ref))
		}
	case "config":
		if !r.ConfigOK {
			return tearhost.Assert("oss-config-complete", "partial OSS accepted")
		}
	case "refuniq":
		if !r.OK {
			return tearhost.Assert("ref-unique", fmt.Sprintf("ref=%s", r.Ref))
		}
	}
	return nil
}

func bmCheck(w *tearhost.World) error { return nil }
