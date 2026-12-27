package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v4"
)

// collect reads the fixed corpus.
func collect(collector, yamlSrc, suite, hand string) []testCase {
	var out []testCase
	add := func(group, root, path string) []byte {
		data, err := os.ReadFile(path)
		if err != nil {
			fatal(err)
		}
		name, _ := filepath.Rel(root, path)
		out = append(out, testCase{group: group, name: name, data: data})
		return data
	}
	walk(collector, func(path string) {
		if isYAML(path) {
			if strings.Contains(path, "/testdata/") {
				add("collector testdata", collector, path)
			} else {
				add("collector other", collector, path)
			}
		}
	})
	walk(yamlSrc, func(path string) {
		if !isYAML(path) {
			return
		}
		data := add("yaml/v4 files", yamlSrc, path)
		// The files are test tables: every string in them is an input or an expected output.
		var doc any
		if yaml.Unmarshal(data, &doc) == nil {
			name, _ := filepath.Rel(yamlSrc, path)
			seen := map[string]bool{}
			eachString(doc, func(s string) {
				if !seen[s] {
					seen[s] = true
					out = append(out, testCase{group: "yaml/v4 strings", name: name, data: []byte(s)})
				}
			})
		}
	})
	walk(suite, func(path string) {
		if strings.HasSuffix(path, ".yaml") {
			add("yaml-test-suite", suite, path)
		}
	})
	walk(hand, func(path string) {
		data, err := os.ReadFile(path)
		if err != nil {
			fatal(err)
		}
		name := filepath.Base(path)
		// Cases are separated by lines of `=====`.
		for _, part := range strings.Split(string(data), "=====\n") {
			out = append(out, testCase{group: "hand-written", name: name, data: []byte(part)})
		}
	})
	return append(out, edgeCases()...)
}

func isYAML(path string) bool {
	return strings.HasSuffix(path, ".yaml") || strings.HasSuffix(path, ".yml")
}

func walk(root string, f func(string)) {
	if root == "" {
		return
	}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			f(path)
		}
		return nil
	})
	if err != nil {
		fatal(err)
	}
}

func eachString(v any, f func(string)) {
	switch v := v.(type) {
	case string:
		f(v)
	case []any:
		for _, e := range v {
			eachString(e, f)
		}
	case map[string]any:
		for k, e := range v {
			f(k)
			eachString(e, f)
		}
	case map[any]any:
		for k, e := range v {
			eachString(k, f)
			eachString(e, f)
		}
	}
}
