package document

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func init() {
	RegisterTear(doc2CaseDef("doc2-compat", []string{"no-email-pipelines"}, func(app *doc2App, c string) error {
		_, file, _, _ := runtime.Caller(0)
		dir := filepath.Dir(file)
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
			if err != nil {
				return err
			}
			content := string(raw)
			if strings.Contains(content, "internal/bankemail") || strings.Contains(content, "internal/financialemail") {
				return tearhost.Assert("no email pipeline import", entry.Name())
			}
		}
		return nil
	}))

	RegisterTear(doc2CaseDef("doc2-race", []string{"recheck-whole-candidate-set"}, func(app *doc2App, c string) error {
		chosen := matchCandidate{ID: "chosen", Score: 0.95}
		runnerUp := matchCandidate{ID: "runner-up", Score: 0.75}
		decided := []matchCandidate{chosen, runnerUp}
		if !sameScreenshotCandidates(decided, []matchCandidate{chosen, runnerUp}) {
			return tearhost.Assert("unchanged set is same decision", "changed")
		}
		for name, now := range map[string][]matchCandidate{
			"non-chosen candidate vanished": {chosen},
			"chosen candidate vanished":     {runnerUp},
			"new candidate appeared":        {chosen, runnerUp, {ID: "new", Score: 0.7}},
			"non-chosen score changed":      {chosen, {ID: "runner-up", Score: 0.9}},
			"chosen score changed":          {{ID: "chosen", Score: 0.8}, runnerUp},
			"everything vanished":           nil,
		} {
			if sameScreenshotCandidates(decided, now) {
				return tearhost.Assert("changed set forces re-decision", name)
			}
		}
		if !sameScreenshotCandidates(nil, nil) {
			return tearhost.Assert("no candidates unchanged", "changed")
		}
		return nil
	}))
}
