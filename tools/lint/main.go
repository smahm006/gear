// Command lint checks Gear's repository conventions from the module root.
package main

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

type checker struct {
	module            string
	productionImports map[string]bool
	testImports       map[string][]string
	tests             map[string]bool
	data              []string
	problems          []string
}

func main() {
	log.SetFlags(0)
	c := checker{
		module:            output("go", "list", "-m"),
		productionImports: make(map[string]bool),
		testImports:       make(map[string][]string),
		tests:             make(map[string]bool),
	}
	for line := range strings.Lines(output("gofmt", "-l", ".")) {
		c.report(strings.TrimSpace(line), "needs gofmt")
	}
	if err := filepath.WalkDir(".", c.visit); err != nil {
		log.Fatal(err)
	}

	// Imports and test declarations can appear after their consumers.
	c.checkTestDependencies()
	for _, path := range c.data {
		c.checkData(path)
	}

	slices.Sort(c.problems)
	for _, problem := range c.problems {
		fmt.Fprintln(os.Stderr, problem)
	}
	if len(c.problems) > 0 {
		os.Exit(1)
	}
}

func output(name string, args ...string) string {
	cmd := exec.Command(name, args...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		log.Fatalf("%s: %v", name, err)
	}
	return strings.TrimSpace(string(out))
}

func (c *checker) report(path, format string, args ...any) {
	c.problems = append(c.problems, path+": "+fmt.Sprintf(format, args...))
}

func (c *checker) visit(path string, entry fs.DirEntry, err error) error {
	if err != nil {
		return err
	}
	name := entry.Name()
	if entry.IsDir() {
		if path == "docs" || path == "bin" || name == "node_modules" || (path != "." && strings.HasPrefix(name, ".")) {
			return filepath.SkipDir
		}
		return nil
	}
	if !entry.Type().IsRegular() {
		return nil
	}
	path = filepath.ToSlash(path)
	if strings.Contains("/"+path, "/testdata/") {
		c.data = append(c.data, path)
		return nil
	}
	if !strings.HasSuffix(name, ".go") {
		return nil
	}
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	test := strings.HasSuffix(name, "_test.go")
	c.checkImports(path, file, test)
	if test {
		c.checkTest(path, file)
	}
	return nil
}
