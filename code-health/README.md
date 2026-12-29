# Code health ratchet

CI counts the problems below on every PR and compares them with `baseline.json`.
A PR may lower a count or keep it the same, but not raise it.

| Counter | What is counted |
|---|---|
| `golangci_issues` | Everything `golangci-lint` reports with `.golangci.yml` |
| `print_calls` | `log.Print*` and `fmt.Print*` calls outside tests |
| `ignored_errors` | Errors not checked or assigned to `_`, outside tests (`errcheck.yml`). Common cleanup calls such as `defer x.Close()` are allowed |

An unchecked error also counts as a `golangci-lint` issue, so fixing it lowers both.

## What happens in CI

- **On a PR**, the check fails if a counter is above the baseline on the target
  branch. The job summary shows which counter went up, by how much and in which files.
- **On a merge to main**, CI lowers `baseline.json` where a count dropped, and adds
  the counts to the dashboard: the README of the `code-health` branch.

If two PRs that pass on their own raise a count together, main ends up above the
baseline. Later PRs then get a warning instead of a failure, unless they add more.

## Running it locally

Needs golangci-lint v2, built with the Go version in `go.mod`:

```bash
GOTOOLCHAIN=go1.25.0 go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.5.0
go run ./scripts/codehealth check origin/main   # what CI does
go run ./scripts/codehealth count               # current counts
```

The baseline is only ever lowered automatically. To raise it on purpose, for example
after adding a lint rule, edit `baseline.json` in a PR and have an admin merge it
over the failing check.

## Setup in GitHub

- Make **Code health ratchet** a required status check on `main`.
- If `main` does not accept direct pushes, add a `CODE_HEALTH_TOKEN` secret holding
  a token that is allowed to push to it. Otherwise CI cannot lower the baseline.
