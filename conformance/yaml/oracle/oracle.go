package main

import (
	"bytes"
	"fmt"
	"runtime"
	"sync"

	"go.yaml.in/yaml/v4"
)

const (
	kindLoad  = 0
	kindValue = 1
	// YAML text that is not marshalled again, because indentation would make that gigabytes.
	kindLoadOnly = 2
)

// A testCase is one input: YAML text, or a value in dump form that only gets marshalled.
type testCase struct {
	group string
	name  string
	kind  byte
	data  []byte
	value any
}

// Sections of a result, in the order the peer writes them.
var sectionNames = []string{"error", "value", "marshal", "sprint", "type"}

type result struct {
	sections [5][]byte
	// The Go implementation panicked.
	panicked string
	value    any
}

func runGo(c *testCase) (r result) {
	defer func() {
		if p := recover(); p != nil {
			r = result{panicked: fmt.Sprint(p)}
		}
	}()
	v := c.value
	if c.kind != kindValue {
		if err := yaml.Unmarshal(c.data, &v); err != nil {
			r.sections[0] = shrink([]byte(err.Error()))
			return r
		}
	}
	r.value = v
	var b bytes.Buffer
	dump(&b, v)
	r.sections[1] = shrink(b.Bytes())
	if c.kind != kindLoadOnly {
		r.sections[2] = shrink(marshal(v))
	}
	r.sections[3] = shrink(sprint(v))
	r.sections[4] = fmt.Appendf(nil, "%T", v)
	return r
}

func marshal(v any) []byte {
	out, err := yaml.Marshal(v)
	if err != nil {
		return []byte("marshal error: " + err.Error())
	}
	return out
}

func sprint(v any) []byte { return fmt.Appendf(nil, "%v", v) }

func runAllGo(cases []testCase) []result {
	out := make([]result, len(cases))
	var wg sync.WaitGroup
	next := make(chan int, 256)
	for range runtime.NumCPU() {
		wg.Go(func() {
			for i := range next {
				out[i] = runGo(&cases[i])
			}
		})
	}
	for i := range cases {
		next <- i
	}
	close(next)
	wg.Wait()
	return out
}
