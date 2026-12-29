package main

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// count runs every counter on dir, with the lint configs taken from configRoot.
func count(dir, configRoot string) (result, error) {
	res := result{}
	var err error
	if res["golangci_issues"], err = lint(dir, filepath.Join(configRoot, mainConfig)); err != nil {
		return nil, err
	}
	if res["ignored_errors"], err = lint(dir, filepath.Join(configRoot, errcheckConfig)); err != nil {
		return nil, err
	}
	if res["print_calls"], err = printCalls(dir); err != nil {
		return nil, err
	}
	return res, nil
}

func lint(dir, config string) (map[string]int, error) {
	out, err := os.CreateTemp("", "golangci-*.json")
	if err != nil {
		return nil, err
	}
	defer os.Remove(out.Name())
	if err := out.Close(); err != nil {
		return nil, err
	}
	// Limits are repeated here so that a config change cannot hide issues.
	if _, err := command(dir, "golangci-lint", "run", "--config", config,
		"--issues-exit-code=0", "--max-issues-per-linter=0", "--max-same-issues=0",
		"--output.json.path="+out.Name(), "./..."); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(out.Name())
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Issues []struct {
			FromLinter, Text string
			Pos              struct{ Filename string }
		}
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, fmt.Errorf("golangci-lint output: %w", err)
	}
	files := map[string]int{}
	for _, issue := range parsed.Issues {
		// Code that does not compile is only partly linted, so its counts are too low.
		if issue.FromLinter == "typecheck" {
			return nil, fmt.Errorf("code does not compile: %s: %s", issue.Pos.Filename, issue.Text)
		}
		files[issue.Pos.Filename]++
	}
	return files, nil
}

// printCalls counts log.Print* and fmt.Print* calls outside tests.
func printCalls(dir string) (map[string]int, error) {
	files := map[string]int{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != dir && (strings.HasPrefix(name, ".") || name == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}
		// Like the Go toolchain, ignore files starting with "." or "_".
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") ||
			strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
			return nil
		}
		n, err := printCallsInFile(path)
		if err != nil {
			return err
		}
		if n > 0 {
			rel, err := filepath.Rel(dir, path)
			if err != nil {
				return err
			}
			files[filepath.ToSlash(rel)] = n
		}
		return nil
	})
	return files, err
}

func printCallsInFile(path string) (int, error) {
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		return 0, err
	}
	// Names under which this file imports the standard log and fmt packages.
	packages := map[string]bool{}
	for _, imp := range file.Imports {
		importPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			return 0, err
		}
		if importPath != "log" && importPath != "fmt" {
			continue
		}
		if imp.Name != nil {
			packages[imp.Name.Name] = true
		} else {
			packages[importPath] = true
		}
	}
	n := 0
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if pkg, ok := sel.X.(*ast.Ident); ok && packages[pkg.Name] {
			switch sel.Sel.Name {
			case "Print", "Printf", "Println":
				n++
			}
		}
		return true
	})
	return n, nil
}

type fileIncrease struct {
	file       string
	added, now int
}

func increases(before, after map[string]int) []fileIncrease {
	var worse []fileIncrease
	for file, n := range after {
		if n > before[file] {
			worse = append(worse, fileIncrease{file, n - before[file], n})
		}
	}
	sort.Slice(worse, func(i, j int) bool {
		if worse[i].added != worse[j].added {
			return worse[i].added > worse[j].added
		}
		return worse[i].file < worse[j].file
	})
	return worse
}
