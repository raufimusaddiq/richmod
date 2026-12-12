package reviewdomain

import (
	"fmt"
	"strings"
	"testing"
)

func rdaCrossMachineCases() []rdaCase {
	var cases []rdaCase
	for _, line := range rdaLines("cross_machine", "events.txt") {
		fields := strings.Fields(line)
		if len(fields) != 3 {
			panic(fmt.Sprintf("malformed event line %q", line))
		}
		name, pre, want := fields[0], fields[1], fields[2]
		cases = append(cases, rdaCase{"events/" + name, func(t *testing.T, app *rdaApp) {
			f := newCmFixture(t, app)
			f.materialise(parseCmWorld(t, pre))
			f.apply(cmEventName(name))
			if got := f.snapshot(); got != want {
				t.Fatalf("%s: sql=%q bend=%q", name, got, want)
			}
		}})
	}
	lines := rdaLines("cross_machine", "sequences.txt")
	if len(lines) < 50 {
		panic(fmt.Sprintf("sequences.txt has %d lines, want the generated set", len(lines)))
	}
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			panic(fmt.Sprintf("malformed sequence line %q", line))
		}
		id, pre, steps := fields[0], fields[1], fields[2:]
		cases = append(cases, rdaCase{"sequences/" + id, func(t *testing.T, app *rdaApp) {
			f := newCmFixture(t, app)
			f.materialise(parseCmWorld(t, pre))
			for _, step := range steps {
				parts := strings.SplitN(step, ">", 2)
				if len(parts) != 2 {
					t.Fatalf("malformed step %q", step)
				}
				f.apply(parts[0])
				if got := f.snapshot(); got != parts[1] {
					t.Fatalf("%s after %s: sql=%q bend=%q", id, parts[0], got, parts[1])
				}
			}
		}})
	}
	return cases
}

func init() {
	RegisterTear(rdaGoldenDef("rda-cross-machine", rdaCrossMachineCases(), 8))
}
