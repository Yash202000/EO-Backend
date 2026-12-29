// Command codehealth is the code-quality ratchet: it counts known problem types
// and compares them with code-health/baseline.json. See code-health/README.md.
//
//	go run ./scripts/codehealth count             print the current counts
//	go run ./scripts/codehealth check [base-ref]  fail if a counter went up
//	go run ./scripts/codehealth update            lower the baseline to the current counts
//	go run ./scripts/codehealth publish <dir>     update + add the counts to the dashboard in <dir>
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	baselinePath   = "code-health/baseline.json"
	mainConfig     = ".golangci.yml"
	errcheckConfig = "code-health/errcheck.yml"
)

type counter struct{ key, label string }

var counters = []counter{
	{"golangci_issues", "golangci-lint issues"},
	{"print_calls", "log.Print / fmt.Print calls"},
	{"ignored_errors", "Ignored errors"},
}

// result maps counter key -> file -> number of problems.
type result map[string]map[string]int

func (r result) totals() map[string]int {
	totals := map[string]int{}
	for _, c := range counters {
		totals[c.key] = 0
		for _, n := range r[c.key] {
			totals[c.key] += n
		}
	}
	return totals
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		say(os.Stderr, "codehealth: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: codehealth count | check [base-ref] | update | publish <dir>")
	}
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(root, errcheckConfig)); err != nil {
		return errors.New("run this from the repository root")
	}

	switch args[0] {
	case "count":
		res, err := count(root, root)
		if err != nil {
			return err
		}
		say(os.Stdout, "%s", mustJSON(res.totals()))
		return nil
	case "check":
		base := ""
		if len(args) > 1 {
			base = args[1]
		}
		return check(root, base)
	case "update":
		res, err := count(root, root)
		if err != nil {
			return err
		}
		return update(res.totals())
	case "publish":
		if len(args) < 2 {
			return errors.New("publish needs the dashboard directory")
		}
		return publish(root, args[1])
	}
	return fmt.Errorf("unknown command %q", args[0])
}

// check fails when a counter is above the baseline. With a base ref, the limit is
// the baseline committed there (so a PR cannot raise its own limit), and the
// files that got worse are listed.
func check(root, base string) error {
	baseline, err := readBaseline(base)
	if err != nil {
		return err
	}
	current, err := count(root, root)
	if err != nil {
		return err
	}
	totals := current.totals()

	above := false
	for _, c := range counters {
		above = above || totals[c.key] > baseline[c.key]
	}
	// Counting the base takes as long as counting the PR, so only do it when needed.
	var before result
	if above && base != "" {
		if before, err = countRef(root, base); err != nil {
			return err
		}
	}

	var table, details strings.Builder
	say(&table, "## Code health\n\n| Counter | Baseline | This change | Difference | |\n|---|--:|--:|--:|---|\n")
	failed := 0
	for _, c := range counters {
		now, limit := totals[c.key], baseline[c.key]
		status := "✅"
		switch {
		case now < limit:
			status = "🎉 lower"
		case now > limit && before != nil && now <= before.totals()[c.key]:
			status = "⚠️ already above the baseline on the base branch, not caused by this change"
		case now > limit:
			status = "❌ went up"
			failed++
			say(&details, "\n### ❌ %s: %d → %d (+%d)\n\n", c.label, limit, now, now-limit)
			if before != nil {
				worse := increases(before[c.key], current[c.key])
				for _, f := range worse {
					say(&details, "- `%s` +%d (now %d)\n", f.file, f.added, f.now)
				}
				annotate(c.label, now-limit, worse)
			} else {
				say(&details, "Pass a base ref to see which files got worse, e.g. `check origin/main`.\n")
			}
		}
		say(&table, "| %s | %d | %d | %s | %s |\n", c.label, limit, now, signed(now-limit), status)
	}
	if err := report(table.String() + details.String()); err != nil {
		return err
	}
	if failed > 0 {
		return fmt.Errorf("%d counter(s) went up; fix the new problems listed above", failed)
	}
	return nil
}

// update lowers the baseline where the count dropped. It never raises it.
func update(totals map[string]int) error {
	baseline, err := readBaseline("")
	if errors.Is(err, os.ErrNotExist) {
		baseline = totals
	} else if err != nil {
		return err
	}
	for _, c := range counters {
		old, known := baseline[c.key]
		if !known || totals[c.key] < old {
			baseline[c.key] = totals[c.key]
		}
		say(os.Stdout, "%s: count %d, baseline %d\n", c.label, totals[c.key], baseline[c.key])
	}
	return os.WriteFile(baselinePath, []byte(mustJSON(baseline)), 0o644)
}

func readBaseline(ref string) (map[string]int, error) {
	data, err := os.ReadFile(baselinePath)
	if ref != "" {
		// The base has no baseline yet in the PR that introduces it: keep the local one.
		if fromRef, gitErr := exec.Command("git", "show", ref+":"+baselinePath).Output(); gitErr == nil {
			data, err = fromRef, nil
		} else if _, refErr := command(".", "git", "rev-parse", "--verify", ref+"^{commit}"); refErr != nil {
			return nil, refErr
		}
	}
	if err != nil {
		return nil, err
	}
	baseline := map[string]int{}
	return baseline, json.Unmarshal(data, &baseline)
}

// countRef counts the problems at another commit, using the current rules.
func countRef(root, ref string) (res result, err error) {
	tmp, err := os.MkdirTemp("", "codehealth-")
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(tmp, "base")
	if _, err := command(root, "git", "worktree", "add", "--detach", dir, ref); err != nil {
		return nil, err
	}
	defer func() {
		_, rmErr := command(root, "git", "worktree", "remove", "--force", dir)
		err = errors.Join(err, rmErr, os.RemoveAll(tmp))
	}()
	return count(dir, root)
}

func command(dir, name string, args ...string) ([]byte, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w\n%s", name, strings.Join(args, " "), err, out)
	}
	return out, nil
}

// say writes formatted output; a failed write to stdout or a buffer is not actionable.
func say(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, format, args...) //nolint:errcheck // see above
}

func mustJSON(v any) string {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		panic(err)
	}
	return string(data) + "\n"
}
