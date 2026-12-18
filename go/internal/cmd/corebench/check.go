package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
)

// budget is one line of a budgets file: the warm p95 (ms) a query must stay under.
type budget struct {
	name  string
	p95Ms float64
}

// parseBudgets reads a budgets file: `<query name> <p95 ms>` per line, blank lines and `#` comments ignored.
func parseBudgets(r io.Reader) ([]budget, error) {
	var out []budget
	seen := map[string]bool{}
	sc := bufio.NewScanner(r)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 2 {
			return nil, fmt.Errorf("line %d: want `<query name> <p95 ms>`", n)
		}
		ms, err := strconv.ParseFloat(f[1], 64)
		if err != nil || ms <= 0 || math.IsNaN(ms) || math.IsInf(ms, 0) {
			return nil, fmt.Errorf("line %d: bad budget %q", n, f[1])
		}
		if seen[f[0]] {
			return nil, fmt.Errorf("line %d: duplicate query %s", n, f[0])
		}
		seen[f[0]] = true
		out = append(out, budget{f[0], ms})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, errors.New("empty budget file")
	}
	return out, nil
}

// checkedQuery is the part of a results.json entry the check reads (the file is decoded without the runner's types).
type checkedQuery struct {
	Name       string  `json:"name"`
	SameAs     string  `json:"same_as"`
	Warm       latency `json:"warm"`
	Equivalent *bool   `json:"equivalent"`
	EquivNote  string  `json:"equivalence_note"`
	Error      string  `json:"error"`
}

// checkReport compares the results with the budgets and returns one report line per budget and the failures. A query
// fails when its p95 is over the budget, when it errored, when its business result differs from its reference, or when
// the budget names a query that was not run (a renamed query must not silently lose its budget).
func checkReport(queries []checkedQuery, bs []budget) (lines, failures []string) {
	by := map[string]*checkedQuery{}
	for i := range queries {
		by[queries[i].Name] = &queries[i]
	}
	for _, b := range bs {
		q := by[b.name]
		switch {
		case q == nil:
			failures = append(failures, fmt.Sprintf("%s: not in the results", b.name))
			lines = append(lines, fmt.Sprintf("FAIL %-48s missing", b.name))
		case q.Error != "":
			failures = append(failures, fmt.Sprintf("%s: error: %s", b.name, q.Error))
			lines = append(lines, fmt.Sprintf("FAIL %-48s error", b.name))
		case q.Equivalent != nil && !*q.Equivalent:
			failures = append(failures, fmt.Sprintf("%s: result differs from its reference (%s)", b.name, q.EquivNote))
			lines = append(lines, fmt.Sprintf("FAIL %-48s result differs", b.name))
		case q.Warm.N <= 0 || q.Warm.P95 <= 0:
			failures = append(failures, b.name+": missing warm samples or p95")
			lines = append(lines, fmt.Sprintf("FAIL %-48s incomplete timing", b.name))
		case q.SameAs != "" && q.Equivalent == nil:
			failures = append(failures, b.name+": reference not compared")
			lines = append(lines, fmt.Sprintf("FAIL %-48s reference not compared", b.name))
		case q.Warm.P95 > b.p95Ms:
			failures = append(failures, fmt.Sprintf("%s: p95 %.2f ms over budget %.2f ms", b.name, q.Warm.P95, b.p95Ms))
			lines = append(lines, fmt.Sprintf("FAIL %-48s p95 %9.2f > %9.2f ms", b.name, q.Warm.P95, b.p95Ms))
		default:
			lines = append(lines, fmt.Sprintf("ok   %-48s p95 %9.2f <= %8.2f ms (p50 %.2f)", b.name, q.Warm.P95, b.p95Ms, q.Warm.P50))
		}
	}
	// every compared pair must still agree, budget or not
	for _, q := range queries {
		if q.Equivalent != nil && !*q.Equivalent {
			msg := fmt.Sprintf("%s: result differs from its reference (%s)", q.Name, q.EquivNote)
			dup := false
			for _, f := range failures {
				dup = dup || strings.HasPrefix(f, q.Name+":")
			}
			if !dup {
				failures = append(failures, msg)
			}
		}
	}
	return lines, failures
}

func checkCmd(args []string) error {
	fs := flag.NewFlagSet("check", flag.ExitOnError)
	results := fs.String("results", "", "results.json of a run")
	budgets := fs.String("budgets", "", "budgets file: `<query name> <p95 ms>` per line")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *results == "" || *budgets == "" {
		return errors.New("-results and -budgets are required")
	}
	bf, err := os.Open(*budgets)
	if err != nil {
		return err
	}
	defer func() { _ = bf.Close() }()
	bs, err := parseBudgets(bf)
	if err != nil {
		return fmt.Errorf("%s: %w", *budgets, err)
	}
	raw, err := os.ReadFile(*results)
	if err != nil {
		return err
	}
	var rep struct {
		Queries []checkedQuery `json:"queries"`
	}
	if err := json.Unmarshal(raw, &rep); err != nil {
		return fmt.Errorf("%s: %w", *results, err)
	}
	lines, failures := checkReport(rep.Queries, bs)
	fmt.Println(strings.Join(lines, "\n"))
	if len(failures) > 0 {
		return fmt.Errorf("%d of %d budgets breached:\n  %s", len(failures), len(bs), strings.Join(failures, "\n  "))
	}
	fmt.Printf("all %d budgets met\n", len(bs))
	return nil
}

// restrictToBudgets keeps the queries a budgets file names and the references (`same-as`) they are compared with, so a
// smoke run measures what it judges and nothing else. A budget naming no query file is an error.
func restrictToBudgets(qs []*query, file string) ([]*query, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	bs, err := parseBudgets(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	want := map[string]bool{}
	for _, b := range bs {
		want[b.name] = true
	}
	var out []*query
	have := map[string]bool{}
	for _, q := range qs {
		if want[q.Name] {
			have[q.Name] = true
			if q.SameAs != "" {
				want[q.SameAs] = true
			}
		}
	}
	for _, q := range qs {
		if want[q.Name] {
			out = append(out, q)
		}
	}
	for _, b := range bs {
		if !have[b.name] {
			return nil, fmt.Errorf("%s: budget for %s, but no such query file", file, b.name)
		}
	}
	return out, nil
}
