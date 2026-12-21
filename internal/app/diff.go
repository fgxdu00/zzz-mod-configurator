package app

import "strings"

type DiffLine struct {
	Op   string `json:"op"` // " ", "+", "-" or "…" for skipped lines
	Text string `json:"text"`
}

// Diff returns the changed lines with a little context (Myers' algorithm).
func Diff(before, after string) []DiffLine {
	a, b := strings.Split(before, "\n"), strings.Split(after, "\n")
	var full []DiffLine
	add := func(op, t string) {
		full = append(full, DiffLine{op, strings.ToValidUTF8(strings.TrimRight(t, "\r"), "?")})
	}
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	post := 0
	for post < len(a)-pre && post < len(b)-pre && a[len(a)-1-post] == b[len(b)-1-post] {
		post++
	}
	for _, t := range a[:pre] {
		add(" ", t)
	}
	middle(a[pre:len(a)-post], b[pre:len(b)-post], add)
	for _, t := range a[len(a)-post:] {
		add(" ", t)
	}
	const ctx = 2
	keep := make([]bool, len(full))
	for i, l := range full {
		if l.Op != " " {
			for j := max(0, i-ctx); j <= min(len(full)-1, i+ctx); j++ {
				keep[j] = true
			}
		}
	}
	out := []DiffLine{}
	for i, l := range full {
		if keep[i] {
			out = append(out, l)
		} else if len(out) > 0 && out[len(out)-1].Op != "…" {
			out = append(out, DiffLine{"…", ""})
		}
	}
	if len(out) > 0 && out[len(out)-1].Op == "…" {
		out = out[:len(out)-1]
	}
	return out
}

func middle(a, b []string, add func(op, t string)) {
	n, m := len(a), len(b)
	const limit = 2500
	v := map[int]int{1: 0}
	var trace []map[int]int
	for d := 0; d <= n+m && d <= limit; d++ {
		snap := make(map[int]int, 2*d+2)
		for k, x := range v {
			snap[k] = x
		}
		trace = append(trace, snap)
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || k != d && v[k-1] < v[k+1] {
				x = v[k+1]
			} else {
				x = v[k-1] + 1
			}
			for x < n && x-k < m && a[x] == b[x-k] {
				x++
			}
			v[k] = x
			if x >= n && x-k >= m {
				walk(a, b, trace, add)
				return
			}
		}
	}
	for _, t := range a {
		add("-", t)
	}
	for _, t := range b {
		add("+", t)
	}
}

func walk(a, b []string, trace []map[int]int, add func(op, t string)) {
	var rev []DiffLine
	x, y := len(a), len(b)
	for d := len(trace) - 1; d >= 0; d-- {
		v, k := trace[d], x-y
		pk := k - 1
		if k == -d || k != d && v[k-1] < v[k+1] {
			pk = k + 1
		}
		px := v[pk]
		py := px - pk
		for x > px && y > py && x > 0 && y > 0 {
			x, y = x-1, y-1
			rev = append(rev, DiffLine{" ", a[x]})
		}
		if d > 0 {
			if x == px {
				rev = append(rev, DiffLine{"+", b[py]})
			} else {
				rev = append(rev, DiffLine{"-", a[px]})
			}
			x, y = px, py
		}
	}
	for i := len(rev) - 1; i >= 0; i-- {
		add(rev[i].Op, rev[i].Text)
	}
}
