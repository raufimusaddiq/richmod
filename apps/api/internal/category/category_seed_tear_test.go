package category

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

var catSlug = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

type csState struct {
	Seeded bool `json:"seeded"`
}

func init() {
	RegisterTear(categorySeedDef())
}

func categorySeedDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "category-seed",
			Description: "Indonesian defaults seed idempotently with unique slugs and known parents",
			MaxSteps:    6,
		},
		NewState: func() any { return &csState{} },
		Open: func(ctx tearhost.Ctx) (any, error) {
			url := os.Getenv("TEST_DATABASE_URL")
			if url == "" {
				return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
			}
			pool, err := pgxpool.New(context.Background(), url)
			if err != nil {
				return nil, err
			}
			trial := testsupport.NewTrial(ctx, "category-seed")
			var household string
			if err := pool.QueryRow(context.Background(), `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household).Scan(&household); err != nil {
				pool.Close()
				return nil, err
			}
			return map[string]any{"pool": pool, "household": household}, nil
		},
		Close: func(app any) error {
			app.(map[string]any)["pool"].(*pgxpool.Pool).Close()
			return nil
		},
		Observe: func(any, tearhost.Ctx) tearhost.Raw { return tearhost.Raw(`{}`) },
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("seed", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("seed")},
					tearhost.GenField{Name: "n", Gen: tearhost.GInt(1, 2)},
				), 1),
				tearhost.Generated("check-defaults", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("check-defaults")},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var in struct {
				Op string `json:"op"`
				N  int    `json:"n"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			m := w.App.(map[string]any)
			pool := m["pool"].(*pgxpool.Pool)
			household := m["household"].(string)
			bg := context.Background()
			if in.Op == "seed" {
				for i := 0; i < in.N; i++ {
					tx, err := pool.Begin(bg)
					if err != nil {
						return nil, err
					}
					if err := SeedIndonesianDefaults(bg, tx, household); err != nil {
						_ = tx.Rollback(bg)
						return nil, err
					}
					if err := tx.Commit(bg); err != nil {
						return nil, err
					}
				}
				w.State.(*csState).Seeded = true
			}
			seen := map[string]bool{}
			order := []string{}
			for _, c := range IndonesianDefaults {
				if seen[c.Slug] {
					return tearhost.Raw(`{"dup":true}`), nil
				}
				seen[c.Slug] = true
				order = append(order, c.Slug)
			}
			var count int
			_ = pool.QueryRow(bg, `SELECT count(*) FROM category WHERE household_id=$1`, household).Scan(&count)
			b, _ := json.Marshal(map[string]any{"op": in.Op, "count": count, "seeded": w.State.(*csState).Seeded})
			return b, nil
		},
		Reply: func(_ *tearhost.World, _ tearhost.Sent, raw tearhost.Raw) error {
			var r struct {
				Op     string `json:"op"`
				Count  int    `json:"count"`
				Seeded bool   `json:"seeded"`
			}
			if err := json.Unmarshal(raw, &r); err != nil {
				return err
			}
			seen := map[string]bool{}
			for _, c := range IndonesianDefaults {
				if c.Name == "" || c.Slug == "" {
					return tearhost.Assert("default-has-name-slug", fmt.Sprintf("empty name/slug: %#v", c))
				}
				if !catSlug.MatchString(c.Slug) {
					return tearhost.Assert("default-slug-shape", c.Slug)
				}
				if seen[c.Slug] {
					return tearhost.Assert("default-slugs-unique", "duplicate slug "+c.Slug)
				}
				seen[c.Slug] = true
			}
			for _, c := range IndonesianDefaults {
				if c.ParentSlug != "" && !seen[c.ParentSlug] {
					return tearhost.Assert("default-parent-known", fmt.Sprintf("%s parent %s unknown", c.Slug, c.ParentSlug))
				}
			}
			if r.Op == "seed" && r.Seeded && r.Count != len(IndonesianDefaults) {
				return tearhost.Mismatch("seed-count-idempotent", len(IndonesianDefaults), r.Count)
			}
			return nil
		},
		Check: func(w *tearhost.World) error {
			m := w.App.(map[string]any)
			pool := m["pool"].(*pgxpool.Pool)
			household := m["household"].(string)
			bg := context.Background()
			if !w.State.(*csState).Seeded {
				return nil
			}
			var count int
			if err := pool.QueryRow(bg, `SELECT count(*) FROM category WHERE household_id=$1`, household).Scan(&count); err != nil {
				return err
			}
			if count != len(IndonesianDefaults) {
				return tearhost.Mismatch("seed-count-idempotent", len(IndonesianDefaults), count)
			}
			rows, err := pool.Query(bg, `SELECT c.slug,COALESCE(p.slug,'') FROM category c LEFT JOIN category p ON p.id=c.parent_id WHERE c.household_id=$1`, household)
			if err != nil {
				return err
			}
			defer rows.Close()
			bySlugParent := map[string]string{}
			for rows.Next() {
				var slug, parent string
				if err := rows.Scan(&slug, &parent); err != nil {
					return err
				}
				bySlugParent[slug] = parent
			}
			for _, c := range IndonesianDefaults {
				got, ok := bySlugParent[c.Slug]
				if !ok {
					return tearhost.Assert("seeded-slug-present", "missing slug "+c.Slug)
				}
				if got != c.ParentSlug {
					return tearhost.Mismatch("seeded-parent", c.ParentSlug, got)
				}
			}
			return nil
		},
	}
}
