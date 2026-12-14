package document

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/api/internal/auth"
	"github.com/raufimusaddiq/richmod/apps/api/internal/blob"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func init() {
	RegisterTear(docDef())
}

type docApp struct {
	pool        *pgxpool.Pool
	h           *Handler
	root        string
	stamp       string
	hh          string
	foreign     string
	user        string
	fuser       string
	pngA        []byte
	pngB        []byte
	docs        []string
	fdocs       []string
	blobs       int
	jobN        int
	auditN      int
	uploadedIDs []string
}

type docAction struct {
	Op       string `json:"op"`
	Kind     string `json:"kind"`
	Idx      int    `json:"idx"`
	Limit    string `json:"limit"`
	Cursor   string `json:"cursor"`
	Who      string `json:"who"`
	Filename string `json:"filename"`
}

type docReply struct {
	Op     string `json:"op"`
	Status int    `json:"status"`
	Kind   string `json:"kind,omitempty"`
}

func docDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info:     tearhost.TestInfo{ID: "document-model", Description: "image validation, upload dedupe and duplicate-page refusal, list scoping/paging, reprocess once, thumbnail etag", MaxSteps: 12, Hosts: []string{"app"}, Concurrency: 2},
		NewState: func() any { return &struct{}{} },
		Open:     docOpen,
		Close:    func(app any) error { app.(*docApp).pool.Close(); return nil },
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"docs": len(app.(*docApp).docs)})
			return b
		},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("upload", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("upload")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("one", "two-distinct", "dup-same", "repeat", "mismatch", "garbage", "traversal-name", "empty", "who-none")},
					tearhost.GenField{Name: "filename", Gen: tearhost.GElement("page.png", "../../outside.png", "receipt.jpg")},
				), 3),
				tearhost.Generated("list-check", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("list-check")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("scoped", "walk", "bad-cursor", "bad-limit")},
					tearhost.GenField{Name: "limit", Gen: tearhost.GElement("", "1", "2")},
				), 2),
				tearhost.Generated("reprocess", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("reprocess")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("failed", "nonfailed", "foreign")},
				), 2),
				tearhost.Generated("content-access", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("content-access")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GInt(-1, 3)},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("own-thumb", "own-pages", "own-extraction", "foreign", "malformed")},
				), 2),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := docRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: docRound,
	}
}

func docPNG(w, h int, seed byte) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: seed, G: uint8(seed + 10), B: 40, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func docOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (any, error) { pool.Close(); return nil, err }
	trial := testsupport.NewTrial(ctx, "document-model")
	stamp := fmt.Sprintf("%d", time.Now().UnixNano())
	root := ctx.DataDir + "/blobs"
	if err := os.MkdirAll(root, 0700); err != nil {
		return fail(err)
	}
	storage, err := blob.NewLocal(root)
	if err != nil {
		return fail(err)
	}
	a := &docApp{pool: pool, h: NewHandlerWithStorage(pool, storage), root: root, stamp: stamp, pngA: docPNG(12, 8, 20), pngB: docPNG(14, 9, 90)}
	bg := context.Background()
	if err := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household).Scan(&a.hh); err != nil {
		return fail(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household+"-foreign").Scan(&a.foreign); err != nil {
		return fail(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Doc','unused') RETURNING id`, fmt.Sprintf("%s-%s@example.test", trial.Prefix, stamp)).Scan(&a.user); err != nil {
		return fail(err)
	}
	if _, err := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, a.hh, a.user); err != nil {
		return fail(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'DocF','unused') RETURNING id`, fmt.Sprintf("%s-f-%s@example.test", trial.Prefix, stamp)).Scan(&a.fuser); err != nil {
		return fail(err)
	}
	if _, err := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, a.foreign, a.fuser); err != nil {
		return fail(err)
	}
	return a, nil
}

func (a *docApp) prin(user, hh string) auth.Principal {
	return auth.Principal{UserID: user, Household: &auth.Membership{HouseholdID: hh, Role: "OWNER"}}
}

func (a *docApp) uploadBody(images [][]byte, names []string) (*bytes.Buffer, string) {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for i, img := range images {
		name := names[i]
		if name == "" {
			name = fmt.Sprintf("page-%d.png", i)
		}
		part, _ := w.CreateFormFile("file", name)
		_, _ = part.Write(img)
	}
	_ = w.Close()
	return &body, w.FormDataContentType()
}

func docRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*docApp)
	acts := make([]docAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]docReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = docDo(a, acts[i])
		}(i)
	}
	wg.Wait()
	for i := range replies {
		if err := docJudge(a, acts[i], replies[i]); err != nil {
			return nil, err
		}
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func docDo(a *docApp, act docAction) docReply {
	switch act.Op {
	case "upload":
		fn := "page.png"
		if act.Kind == "mismatch" {
			fn = "receipt.jpg"
		} else if act.Kind == "traversal-name" {
			fn = "../../outside.png"
		}
		var images [][]byte
		var names []string
		switch act.Kind {
		case "one", "repeat":
			images = [][]byte{a.pngA}
		case "two-distinct":
			images = [][]byte{a.pngA, a.pngB}
		case "dup-same":
			images = [][]byte{a.pngA, a.pngA}
		case "mismatch":
			images = [][]byte{a.pngA}
			fn = "receipt.jpg"
			act.Filename = "receipt.jpg"
		case "garbage":
			images = [][]byte{[]byte("not an image at all")}
		case "traversal-name":
			images = [][]byte{a.pngA}
			fn = "../../outside.png"
		case "empty":
			images = [][]byte{}
		case "who-none":
			images = [][]byte{a.pngA}
		}
		names = make([]string, len(images))
		for i := range images {
			names[i] = fn
		}
		body, ctype := a.uploadBody(images, names)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/documents", body)
		req.Header.Set("Content-Type", ctype)
		if act.Kind != "who-none" {
			req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.prin(a.user, a.hh)))
		}
		rec := httptest.NewRecorder()
		a.h.Upload(rec, req)
		if rec.Code == http.StatusCreated {
			var resp struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &resp)
			a.docs = append(a.docs, resp.ID)
			a.uploadedIDs = append(a.uploadedIDs, resp.ID)
		}
		a.blobs = docCountFiles(a.root)
		return docReply{Op: act.Op, Status: rec.Code, Kind: act.Kind}
	case "list-check":
		return docList(a, act)
	case "reprocess":
		return docReprocess(a, act)
	case "content-access":
		return docContent(a, act)
	}
	return docReply{Op: act.Op, Status: -1}
}

func docCountFiles(root string) int {
	n := 0
	_ = filepath.WalkDir(root, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}

func docList(a *docApp, act docAction) docReply {
	limit := act.Limit
	cursor := ""
	bad := act.Kind == "bad-cursor" || act.Kind == "bad-limit"
	path := "/api/v1/documents"
	q := []string{}
	if limit != "" {
		q = append(q, "limit="+limit)
	}
	if cursor != "" {
		q = append(q, "cursor="+cursor)
	}
	if act.Kind == "bad-cursor" {
		q = append(q, "cursor=not-a-cursor")
	}
	if len(q) > 0 {
		path += "?" + strings.Join(q, "&")
	}
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.prin(a.user, a.hh)))
	rec := httptest.NewRecorder()
	a.h.List(rec, req)
	if bad {
		if act.Kind == "bad-limit" {
			rec2 := httptest.NewRecorder()
			req2 := httptest.NewRequest(http.MethodGet, "/api/v1/documents?limit=0", nil)
			req2 = req2.WithContext(auth.ContextWithPrincipal(req2.Context(), a.prin(a.user, a.hh)))
			a.h.List(rec2, req2)
			if rec2.Code == http.StatusBadRequest {
				return docReply{Op: act.Op, Status: 400}
			}
			return docReply{Op: act.Op, Status: rec2.Code, Kind: "bad-limit-accepted"}
		}
		if rec.Code == http.StatusBadRequest {
			return docReply{Op: act.Op, Status: 400}
		}
		return docReply{Op: act.Op, Status: rec.Code, Kind: "bad-accepted"}
	}
	if rec.Code != http.StatusOK {
		return docReply{Op: act.Op, Status: rec.Code, Kind: rec.Body.String()}
	}
	var items []map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &items)
	ids := []string{}
	for _, it := range items {
		if id, _ := it["id"].(string); id != "" {
			ids = append(ids, id)
		}
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			return docReply{Op: act.Op, Status: 500, Kind: "dup-list"}
		}
		seen[id] = true
	}
	for _, id := range ids {
		found := false
		for _, d := range append(append([]string{}, a.docs...), a.fdocs...) {
			if d == id {
				found = true
			}
		}
		if !found {
			return docReply{Op: act.Op, Status: 500, Kind: "foreign-leak:" + id}
		}
	}
	if act.Kind == "walk" {
		cur := rec.Header().Get("X-Next-Cursor")
		seenAll := map[string]bool{}
		for _, id := range ids {
			seenAll[id] = true
		}
		for cur != "" {
			r2 := httptest.NewRequest(http.MethodGet, "/api/v1/documents?limit=1&cursor="+cur, nil)
			r2 = r2.WithContext(auth.ContextWithPrincipal(r2.Context(), a.prin(a.user, a.hh)))
			rec2 := httptest.NewRecorder()
			a.h.List(rec2, r2)
			if rec2.Code != http.StatusOK {
				return docReply{Op: act.Op, Status: rec2.Code}
			}
			var its []map[string]any
			_ = json.Unmarshal(rec2.Body.Bytes(), &its)
			for _, it := range its {
				id, _ := it["id"].(string)
				if seenAll[id] {
					return docReply{Op: act.Op, Status: 500, Kind: "walk-repeat"}
				}
				seenAll[id] = true
			}
			cur = rec2.Header().Get("X-Next-Cursor")
		}
		_ = seenAll
	}
	return docReply{Op: act.Op, Status: 200, Kind: fmt.Sprint(len(ids))}
}

func docSeedFailed(a *docApp) string {
	ctx := context.Background()
	var src, attach, doc string
	ext := "failed-" + a.stamp + fmt.Sprint(time.Now().UnixNano())
	if err := a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'WEB_IMAGE',$2,now(),$3,'FAILED') RETURNING id`, a.hh, ext, []byte(ext)).Scan(&src); err != nil {
		return ""
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',100,10,10,$3) RETURNING id`, a.hh, []byte(ext), a.hh+"/"+ext+".png").Scan(&attach); err != nil {
		return ""
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'RECEIPT','FAILED') RETURNING id`, a.hh, src, attach).Scan(&doc); err != nil {
		return ""
	}
	return doc
}

func docSeedReceived(a *docApp) string {
	ctx := context.Background()
	var src, attach, doc string
	ext := "recv-" + a.stamp + fmt.Sprint(time.Now().UnixNano())
	if err := a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'WEB_IMAGE',$2,now(),$3,'RECEIVED') RETURNING id`, a.hh, ext, []byte(ext)).Scan(&src); err != nil {
		return ""
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',100,10,10,$3) RETURNING id`, a.hh, []byte(ext), a.hh+"/"+ext+".png").Scan(&attach); err != nil {
		return ""
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'RECEIPT','RECEIVED') RETURNING id`, a.hh, src, attach).Scan(&doc); err != nil {
		return ""
	}
	a.docs = append(a.docs, doc)
	return doc
}

func docReprocess(a *docApp, act docAction) docReply {
	ctx := context.Background()
	var docID string
	var status int
	switch act.Kind {
	case "failed":
		docID = docSeedFailed(a)
		if docID == "" {
			return docReply{Op: act.Op, Status: 500, Kind: "seed"}
		}
		a.docs = append(a.docs, docID)
		_, _ = a.pool.Exec(ctx, `INSERT INTO review_item(household_id,document_id,review_type,status,decision) VALUES($1,$2,'DOCUMENT_EXTRACTION_LOW_CONFIDENCE','OPEN','{"version":1,"reasonCode":"DOCUMENT_EXTRACTION_LOW_CONFIDENCE","allowedActions":["REPROCESS_DOCUMENT","IGNORE"]}'::jsonb)`, a.hh, docID)
		codes := make([]int, 2)
		var wg2 sync.WaitGroup
		for rep := 0; rep < 2; rep++ {
			wg2.Add(1)
			go func(rep int) {
				defer wg2.Done()
				req := httptest.NewRequest(http.MethodPost, "/api/v1/documents/"+docID+"/reprocess", nil)
				req.SetPathValue("id", docID)
				req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.prin(a.user, a.hh)))
				rec := httptest.NewRecorder()
				a.h.Reprocess(rec, req)
				codes[rep] = rec.Code
			}(rep)
		}
		wg2.Wait()
		status = codes[0]
		var jobs, audits, resolved, openLeft int
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type='PROCESS_DOCUMENT' AND payload_json->>'document_id'=$1 AND status IN ('PENDING','RUNNING')`, docID).Scan(&jobs)
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE household_id=$1 AND action='REPROCESS_DOCUMENT' AND after_json->>'document_id'=$2`, a.hh, docID).Scan(&audits)
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM review_item WHERE document_id=$1 AND status='RESOLVED' AND resolution_action='REPROCESS_DOCUMENT'`, docID).Scan(&resolved)
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM review_item WHERE document_id=$1 AND status IN ('OPEN','PENDING_SEND')`, docID).Scan(&openLeft)
		if codes[0] == http.StatusAccepted && codes[1] == http.StatusAccepted && jobs == 1 && audits == 1 && resolved == 1 && openLeft == 0 {
			return docReply{Op: act.Op, Status: 202, Kind: "once-resolved"}
		}
		return docReply{Op: act.Op, Status: status, Kind: fmt.Sprintf("codes=%v jobs=%d audits=%d resolved=%d open=%d", codes, jobs, audits, resolved, openLeft)}
	case "nonfailed":
		docID = docSeedReceived(a)
		if docID == "" {
			return docReply{Op: act.Op, Status: 500, Kind: "seed"}
		}
		req := httptest.NewRequest(http.MethodPost, "/api/v1/documents/"+docID+"/reprocess", nil)
		req.SetPathValue("id", docID)
		req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.prin(a.user, a.hh)))
		rec := httptest.NewRecorder()
		a.h.Reprocess(rec, req)
		return docReply{Op: act.Op, Status: rec.Code}
	case "foreign":
		docID = docSeedFailed(a)
		if docID == "" {
			return docReply{Op: act.Op, Status: 500}
		}
		a.fdocs = append(a.fdocs, docID)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/documents/"+docID+"/reprocess", nil)
		req.SetPathValue("id", docID)
		req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.prin(a.fuser, a.foreign)))
		rec := httptest.NewRecorder()
		a.h.Reprocess(rec, req)
		return docReply{Op: act.Op, Status: rec.Code}
	}
	return docReply{Op: act.Op, Status: -1}
}

func docContent(a *docApp, act docAction) docReply {
	if act.Kind == "malformed" {
		for _, h := range []http.HandlerFunc{a.h.Pages, a.h.Extraction, a.h.Thumbnail, a.h.Reprocess, a.h.PageContent} {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/documents/not-a-uuid", nil)
			req.SetPathValue("id", "not-a-uuid")
			req.SetPathValue("index", "0")
			req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.prin(a.user, a.hh)))
			rec := httptest.NewRecorder()
			h(rec, req)
			if rec.Code != http.StatusBadRequest {
				return docReply{Op: act.Op, Status: rec.Code, Kind: "malformed-accepted"}
			}
		}
		return docReply{Op: act.Op, Status: 400}
	}
	if len(a.docs) == 0 || act.Idx < 0 || act.Idx >= len(a.docs) {
		return docReply{Op: act.Op, Status: 404, Kind: "nodoc"}
	}
	docID := a.docs[act.Idx]
	if act.Kind == "own-thumb" || act.Kind == "own-pages" || act.Kind == "own-extraction" {
		found := false
		for _, d := range a.uploadedIDs {
			if d == docID {
				found = true
			}
		}
		if !found {
			return docReply{Op: act.Op, Status: 404, Kind: "nodoc"}
		}
	}
	user, hh := a.user, a.hh
	if act.Kind == "foreign" {
		user, hh = a.fuser, a.foreign
	}
	switch act.Kind {
	case "foreign":
		req := httptest.NewRequest(http.MethodGet, "/api/v1/documents/"+docID+"/thumbnail", nil)
		req.SetPathValue("id", docID)
		req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.prin(user, hh)))
		rec := httptest.NewRecorder()
		a.h.Thumbnail(rec, req)
		return docReply{Op: act.Op, Status: rec.Code}
	case "own-pages":
		req := httptest.NewRequest(http.MethodGet, "/api/v1/documents/"+docID+"/pages", nil)
		req.SetPathValue("id", docID)
		req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.prin(user, hh)))
		rec := httptest.NewRecorder()
		a.h.Pages(rec, req)
		return docReply{Op: act.Op, Status: rec.Code, Kind: rec.Body.String()}
	case "own-extraction":
		req := httptest.NewRequest(http.MethodGet, "/api/v1/documents/"+docID+"/extraction", nil)
		req.SetPathValue("id", docID)
		req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.prin(user, hh)))
		rec := httptest.NewRecorder()
		a.h.Extraction(rec, req)
		return docReply{Op: act.Op, Status: rec.Code}
	case "own-thumb":
		req := httptest.NewRequest(http.MethodGet, "/api/v1/documents/"+docID+"/thumbnail", nil)
		req.SetPathValue("id", docID)
		req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.prin(user, hh)))
		rec := httptest.NewRecorder()
		a.h.Thumbnail(rec, req)
		if rec.Code != http.StatusOK || rec.Header().Get("ETag") == "" {
			return docReply{Op: act.Op, Status: rec.Code, Kind: "no-etag"}
		}
		etag := rec.Header().Get("ETag")
		req2 := httptest.NewRequest(http.MethodGet, "/api/v1/documents/"+docID+"/thumbnail", nil)
		req2.SetPathValue("id", docID)
		req2.Header.Set("If-None-Match", etag)
		req2 = req2.WithContext(auth.ContextWithPrincipal(req2.Context(), a.prin(user, hh)))
		rec2 := httptest.NewRecorder()
		a.h.Thumbnail(rec2, req2)
		if rec2.Code != http.StatusNotModified {
			return docReply{Op: act.Op, Status: rec2.Code, Kind: "not-304"}
		}
		return docReply{Op: act.Op, Status: 200, Kind: "etag-ok"}
	}
	return docReply{Op: act.Op, Status: -1}
}

func docJudge(a *docApp, act docAction, r docReply) error {
	switch act.Op {
	case "upload":
		switch act.Kind {
		case "one", "two-distinct", "traversal-name":
			if r.Status != http.StatusCreated {
				return tearhost.Assert("doc-upload", fmt.Sprintf("kind=%s status=%d", act.Kind, r.Status))
			}
		case "repeat":
			if r.Status != http.StatusCreated {
				return tearhost.Assert("doc-upload-dedupe", fmt.Sprintf("repeat status=%d blobs=%d", r.Status, a.blobs))
			}
		case "dup-same":
			if r.Status != http.StatusConflict {
				return tearhost.Assert("doc-duplicate-page-409", fmt.Sprintf("status=%d blobs=%d", r.Status, a.blobs))
			}
		case "mismatch", "garbage", "empty":
			if r.Status != http.StatusBadRequest {
				return tearhost.Assert("doc-image-validation", fmt.Sprintf("kind=%s status=%d", act.Kind, r.Status))
			}
		case "who-none":
			if r.Status != http.StatusForbidden {
				return tearhost.Assert("doc-upload-household", fmt.Sprintf("status=%d", r.Status))
			}
		}
	case "list-check":
		if act.Kind == "bad-cursor" || act.Kind == "bad-limit" {
			if r.Status != http.StatusBadRequest {
				return tearhost.Assert("doc-list-bad-cursor-limit", fmt.Sprintf("kind=%s limit=%q status=%d %s", act.Kind, act.Limit, r.Status, r.Kind))
			}
			return nil
		}
		if r.Status != 200 {
			return tearhost.Assert("doc-list-scoped-walk", fmt.Sprintf("kind=%s status=%d %s", act.Kind, r.Status, r.Kind))
		}
	case "reprocess":
		if act.Kind == "failed" {
			if r.Status != 202 {
				return tearhost.Assert("doc-reprocess-once", fmt.Sprintf("status=%d %s", r.Status, r.Kind))
			}
		} else if act.Kind == "nonfailed" {
			if r.Status != 409 {
				return tearhost.Assert("doc-reprocess-failed-only", fmt.Sprintf("status=%d", r.Status))
			}
		} else if act.Kind == "foreign" {
			if r.Status != 404 {
				return tearhost.Assert("doc-reprocess-foreign-404", fmt.Sprintf("status=%d", r.Status))
			}
		}
	case "content-access":
		if act.Kind == "malformed" {
			if r.Status != 400 {
				return tearhost.Assert("doc-malformed-uuid-400", fmt.Sprintf("status=%d %s", r.Status, r.Kind))
			}
			return nil
		}
		if len(a.docs) == 0 || act.Idx < 0 || act.Idx >= len(a.docs) {
			return nil
		}
		if act.Kind == "foreign" {
			if r.Status != 404 {
				return tearhost.Assert("doc-foreign-404", fmt.Sprintf("status=%d", r.Status))
			}
		} else if act.Kind == "own-thumb" || act.Kind == "own-pages" || act.Kind == "own-extraction" {
			if r.Kind == "nodoc" {
				return nil
			}
			if act.Kind == "own-thumb" {
				if r.Status != 200 {
					return tearhost.Assert("doc-thumbnail-etag", fmt.Sprintf("status=%d %s", r.Status, r.Kind))
				}
			} else if r.Status != 200 {
				return tearhost.Assert("doc-content-access", fmt.Sprintf("kind=%s status=%d", act.Kind, r.Status))
			}
		} else if r.Status != 200 {
			return tearhost.Assert("doc-content-access", fmt.Sprintf("kind=%s status=%d", act.Kind, r.Status))
		}
	}
	return nil
}
