package main

import (
	"go/ast"
	"path"
	"regexp"
	"strings"
)

var (
	supportName = regexp.MustCompile(`helper|fixture|double|mock|fake|stub|spy|spies|util|support`)
	testStem    = regexp.MustCompile(`^test(_[a-z0-9]+)+$`)
	caseStem    = regexp.MustCompile(`^[a-z0-9]+(_[a-z0-9]+){0,2}$`)
)

func (c *checker) checkTest(filename string, file *ast.File) {
	if supportName.MatchString(path.Base(filename)) && !approvedSupport[filename] {
		c.report(filename, "not an approved test support file")
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || !strings.HasPrefix(fn.Name.Name, "Test") {
			continue
		}
		if fn.Name.Name == "TestMain" {
			if !approvedMains[filename] {
				c.report(filename, "TestMain outside the approved suite entry points")
			}
			continue
		}
		c.tests[path.Join(path.Dir(filename), strings.ToLower(fn.Name.Name))] = true
	}
}

func (c *checker) checkData(filename string) {
	if strings.HasPrefix(filename, sharedData) {
		return
	}
	dir, rest, _ := strings.Cut("/"+filename, "/testdata/")
	_, input, ok := strings.Cut(rest, "/")
	if !ok {
		c.report(filename, "test data must sit in testdata/<feature>/")
		return
	}

	top, cases, multiple := strings.Cut(input, "/")
	stem := strings.TrimSuffix(top, path.Ext(top))
	key := path.Join(strings.TrimPrefix(dir, "/"), strings.ReplaceAll(stem, "_", ""))
	if !testStem.MatchString(stem) || !c.tests[key] {
		c.report(filename, "data name %s does not match a test function in the package", stem)
	}
	if multiple {
		name, _, directory := strings.Cut(cases, "/")
		if !directory {
			name = strings.TrimSuffix(name, path.Ext(name))
		}
		if !caseStem.MatchString(name) {
			c.report(filename, "case stem %s must be at most three lowercase words", name)
		}
		if directory {
			// The loader controls filenames inside a multi-file case.
			return
		}
	}
	if path.Ext(filename) == ".yml" {
		c.report(filename, "YAML test input must use .yaml")
	}
}
