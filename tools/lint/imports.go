package main

import (
	"go/ast"
	"path"
	"regexp"
	"strconv"
	"strings"
)

var yamlLibrary = regexp.MustCompile(`^(gopkg\.in/yaml\.v|go\.yaml\.in/yaml/v)[0-9]+$`)

func (c *checker) checkImports(filename string, file *ast.File, test bool) {
	dir := path.Dir(filename)
	for _, spec := range file.Imports {
		pkg, _ := strconv.Unquote(spec.Path.Value)
		if yamlLibrary.MatchString(pkg) && dir != "internal/yamlx" {
			c.report(filename, "YAML library imported outside internal/yamlx")
		}
		if pkg == "os" && dir != "internal/cli" && usesGetenv(file, spec) {
			c.report(filename, "os.Getenv called outside internal/cli")
		}

		local, own := strings.CutPrefix(pkg, c.module+"/")
		if test {
			host, _, _ := strings.Cut(pkg, "/")
			if !own && strings.Contains(host, ".") {
				c.testImports[pkg] = append(c.testImports[pkg], filename)
			}
			continue
		}
		if strings.HasPrefix(filename, "tools/") || strings.HasPrefix(filename, "tests/") {
			continue
		}
		c.productionImports[pkg] = true
		switch {
		case pkg == "testing", strings.HasPrefix(pkg, "testing/"),
			pkg == "net/http/httptest", own && (local == "tests" || strings.HasPrefix(local, "tests/")):
			c.report(filename, "production code imports test code %s", pkg)
		case own && strings.HasPrefix(local, "tools/"):
			c.report(filename, "production code imports developer tool %s", pkg)
		}
	}
}

func usesGetenv(file *ast.File, spec *ast.ImportSpec) bool {
	name := "os"
	if spec.Name != nil {
		name = spec.Name.Name
	}
	for selector := range ast.Preorder(file) {
		access, ok := selector.(*ast.SelectorExpr)
		if !ok || access.Sel.Name != "Getenv" {
			continue
		}
		if id, ok := access.X.(*ast.Ident); ok && id.Name == name {
			return true
		}
	}
	return false
}

func (c *checker) checkTestDependencies() {
	for pkg, paths := range c.testImports {
		if c.productionImports[pkg] {
			continue
		}
		for _, path := range paths {
			c.report(path, "test-only dependency %s needs owner approval", pkg)
		}
	}
}
