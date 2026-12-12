package blob

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func init() {
	RegisterTear(blobDef())
}

type blobAction struct {
	Op      string `json:"op"`
	Root    string `json:"root"`
	Content string `json:"content"`
	RefKind string `json:"refKind"`
	OSS     string `json:"oss"`
	Size    int    `json:"size"`
}

type blobReply struct {
	Op        string `json:"op"`
	Status    string `json:"status"`
	Ref       string `json:"ref"`
	ReadOk    bool   `json:"readOk"`
	ReadMatch bool   `json:"readMatch"`
	Traversal bool   `json:"traversal"`
	Remote    bool   `json:"remote"`
	Location  string `json:"location"`
}

var blobRefRe = regexp.MustCompile(`^[A-Za-z0-9_-]+/[0-9a-f]{48}(\.[A-Za-z0-9]+)?$`)

func blobDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info:    tearhost.TestInfo{ID: "blob-store", Description: "put/read round-trip, unique server refs, traversal rejection, oversized rejection, local never presigns", MaxSteps: 8, Hosts: []string{"app"}},
		Open: func(ctx tearhost.Ctx) (any, error) {
			dir := filepath.Join(ctx.DataDir, "store")
			return &blobState{dir: dir}, nil
		},
		Close: func(any) error { return nil },
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("roundtrip", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("roundtrip")},
					tearhost.GenField{Name: "content", Gen: tearhost.GElement("image-bytes", "x", "richmod blob tear")},
					tearhost.GenField{Name: "size", Gen: tearhost.GElement(4, 100)},
				), 3),
				tearhost.Generated("traversal", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("traversal")},
					tearhost.GenField{Name: "refKind", Gen: tearhost.GElement("../outside", "../../etc/passwd", "/etc/passwd", "a/../../b", "..")},
				), 2),
				tearhost.Generated("refshape", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("refshape")},
				), 1),
				tearhost.Generated("envcfg", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("envcfg")},
					tearhost.GenField{Name: "oss", Gen: tearhost.GElement("none", "only-endpoint", "only-key", "full-but-invalid")},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act blobAction
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			st := w.App.(*blobState)
			reply, jerr := blobDo(st, act)
			if jerr != nil {
				return nil, jerr
			}
			b, _ := json.Marshal(reply)
			return b, nil
		},
	}
}

type blobState struct {
	dir string
}

func blobDo(st *blobState, act blobAction) (blobReply, error) {
	store, err := NewLocal(st.dir)
	if err != nil {
		return blobReply{Op: act.Op, Status: "newlocal-err"}, tearhost.Assert("blob-root-absolute", "NewLocal rejected temp root")
	}
	ctx := context.Background()
	switch act.Op {
	case "roundtrip":
		payload := []byte(strings.Repeat(act.Content, max(1, act.Size/len(act.Content))))
		ref, err := store.Ref("household-1", ".png")
		if err != nil {
			return blobReply{}, err
		}
		if !blobRefRe.MatchString(ref) {
			return blobReply{}, tearhost.Assert("blob-ref-shape", "ref="+ref)
		}
		if err := store.Put(ctx, ref, payload, "image/png"); err != nil {
			return blobReply{}, tearhost.Assert("blob-put", err.Error())
		}
		got, err := store.Read(ctx, ref)
		if err != nil || string(got) != string(payload) {
			return blobReply{}, tearhost.Assert("blob-roundtrip", "read mismatch")
		}
		if _, remote, err := store.PresignedGet(ctx, ref, "image/png"); err != nil || remote {
			return blobReply{}, tearhost.Assert("blob-local-never-presigns", "local store presigned")
		}
		return blobReply{Op: act.Op, Ref: ref, ReadOk: true, ReadMatch: true}, nil
	case "traversal":
		_, rerr := store.Read(ctx, act.RefKind)
		perr := store.Put(ctx, act.RefKind, []byte("x"), "image/png")
		derr := store.Delete(ctx, act.RefKind)
		_, _, serr := store.PresignedGet(ctx, act.RefKind, "image/png")
		if rerr == nil || perr == nil || derr == nil || serr == nil {
			return blobReply{}, tearhost.Assert("blob-traversal-rejected", act.RefKind+" accepted by an op")
		}
		return blobReply{Op: act.Op, Traversal: true}, nil
	case "refshape":
		r1, e1 := store.Ref("hh", ".png")
		r2, e2 := store.Ref("hh", ".png")
		if e1 != nil || e2 != nil || r1 == r2 || !blobRefRe.MatchString(r1) || !blobRefRe.MatchString(r2) {
			return blobReply{}, tearhost.Assert("blob-ref-unique", "refs collide or malformed")
		}
		if _, err := NewLocal("relative/path"); err == nil {
			return blobReply{}, tearhost.Assert("blob-root-absolute", "relative root accepted")
		}
		big := make([]byte, maxObjectSize+1)
		ref, _ := store.Ref("hh", ".bin")
		_ = store.Put(ctx, ref, big, "application/octet-stream")
		if _, err := store.Read(ctx, ref); err == nil {
			return blobReply{}, tearhost.Assert("blob-oversized-unreadable", "oversized object readable")
		}
		emptyRef, _ := store.Ref("hh", ".bin")
		_ = store.Put(ctx, emptyRef, nil, "application/octet-stream")
		if _, err := store.Read(ctx, emptyRef); err == nil {
			return blobReply{}, tearhost.Assert("blob-empty-unreadable", "empty object readable")
		}
		return blobReply{Op: act.Op, Ref: r1}, nil
	case "envcfg":
		saved := map[string]string{}
		for _, k := range []string{"OSS_ENDPOINT", "OSS_ACCESS_KEY", "OSS_SECRET_KEY", "OSS_BUCKET"} {
			saved[k] = os.Getenv(k)
			defer os.Unsetenv(k)
		}
		defer func() {
			for k, v := range saved {
				_ = os.Setenv(k, v)
			}
		}()
		switch act.OSS {
		case "none":
			_, err := NewFromEnv(st.dir)
			if err != nil {
				return blobReply{}, tearhost.Assert("blob-env-all-or-nothing", "all-unset OSS rejected")
			}
		case "only-endpoint":
			_ = os.Setenv("OSS_ENDPOINT", "https://example.invalid")
			if _, err := NewFromEnv(st.dir); err == nil {
				return blobReply{}, tearhost.Assert("blob-env-all-or-nothing", "partial OSS accepted")
			}
		case "only-key":
			_ = os.Setenv("OSS_ACCESS_KEY", "k")
			if _, err := NewFromEnv(st.dir); err == nil {
				return blobReply{}, tearhost.Assert("blob-env-all-or-nothing", "partial OSS accepted")
			}
		case "full-but-invalid":
			_ = os.Setenv("OSS_ENDPOINT", "https://example.invalid")
			_ = os.Setenv("OSS_ACCESS_KEY", "k")
			_ = os.Setenv("OSS_SECRET_KEY", "s")
			_ = os.Setenv("OSS_BUCKET", "test-bucket")
			s, err := NewFromEnv(st.dir)
			if err != nil || s == nil || s.client == nil {
				return blobReply{}, tearhost.Assert("blob-env-all-or-nothing", "full OSS config rejected at construction")
			}
		}
		return blobReply{Op: act.Op, Status: "ok"}, nil
	}
	return blobReply{Op: act.Op, Status: "unknown"}, nil
}
