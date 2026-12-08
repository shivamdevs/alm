package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"
	"text/tabwriter"
	"text/template"
	"time"
	"unicode/utf8"
)

// Column limits for `alm ls`, like docker's truncated columns. --no-trunc lifts them.
const (
	maxCommandWidth = 60
	maxNoteWidth    = 48
)

// aliasType is the TYPE column: alias, script or linked (a script alm points at).
func aliasType(a Alias) string {
	switch {
	case a.Script == nil:
		return "alias"
	case a.Script.Linked:
		return "linked"
	default:
		return "script"
	}
}

// aliasTarget is the COMMAND column: the command, or the script's path.
func aliasTarget(a Alias) string {
	if a.Script != nil {
		return tildePath(a.scriptFile())
	}
	return strings.ReplaceAll(a.Command, "\n", " ⏎ ")
}

func truncate(s string, n int) string {
	if n <= 0 || utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

// truncateLeft keeps the end of s (for paths, where the file name matters most).
func truncateLeft(s string, n int) string {
	if n <= 0 || utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return "…" + string(r[len(r)-n+1:])
}

// tableOpts are the `alm ls` display switches.
type tableOpts struct {
	status bool // STATUS column (-a, -d, -l)
	long   bool // -l: also UPDATED
	human  bool // -h: "3d ago" instead of dates
	trunc  bool // false with --no-trunc
}

// formatTime renders an alias timestamp for the UPDATED column.
func formatTime(t time.Time, human bool) string {
	if t.IsZero() {
		return "-"
	}
	if !human {
		return t.Local().Format("2006-01-02 15:04")
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	case d < 365*24*time.Hour:
		return fmt.Sprintf("%dmo ago", int(d.Hours()/24/30))
	}
	return fmt.Sprintf("%dy ago", int(d.Hours()/24/365))
}

// printTable prints aliases as an aligned table with a header row:
//
//	ALIAS   TYPE   [STATUS]   [UPDATED]   COMMAND   NOTE
func printTable(items []Alias, o tableOpts) {
	header := []string{"ALIAS", "TYPE"}
	if o.status {
		header = append(header, "STATUS")
	}
	if o.long {
		header = append(header, "UPDATED")
	}
	header = append(header, "COMMAND", "NOTE")

	rows := make([][]string, len(items))
	for i, a := range items {
		cmd, note := aliasTarget(a), a.Description
		if o.trunc {
			if a.Script != nil {
				cmd = truncateLeft(cmd, maxCommandWidth)
			} else {
				cmd = truncate(cmd, maxCommandWidth)
			}
			note = truncate(note, maxNoteWidth)
		}
		row := []string{a.Name, aliasType(a)}
		if o.status {
			status := "enabled"
			if !a.Enabled {
				status = "disabled"
			}
			row = append(row, status)
		}
		if o.long {
			row = append(row, formatTime(a.UpdatedAt, o.human))
		}
		rows[i] = append(row, cmd, note)
	}

	// Drop the NOTE column when nothing has one.
	last := len(header) - 1
	empty := true
	for _, r := range rows {
		if r[last] != "" {
			empty = false
			break
		}
	}
	if empty {
		header = header[:last]
		for i := range rows {
			rows[i] = rows[i][:last]
		}
	}

	widths := make([]int, len(header))
	for i, h := range header {
		widths[i] = utf8.RuneCountInString(h)
	}
	for _, r := range rows {
		for i, c := range r {
			widths[i] = max(widths[i], utf8.RuneCountInString(c))
		}
	}

	line := func(cells []string, paint func(col int, s string) string) string {
		var b strings.Builder
		for i, c := range cells {
			if i == len(cells)-1 {
				b.WriteString(paint(i, c)) // no trailing padding
				break
			}
			pad := strings.Repeat(" ", widths[i]-utf8.RuneCountInString(c)+3)
			b.WriteString(paint(i, c) + pad)
		}
		return strings.TrimRight(b.String(), " ")
	}

	fmt.Println(line(header, func(_ int, s string) string { return bold(s) }))
	statusCol, noteCol := slices.Index(header, "STATUS"), -1
	if !empty {
		noteCol = len(header) - 1
	}
	for i, r := range rows {
		enabled := items[i].Enabled
		fmt.Println(line(r, func(col int, s string) string {
			switch {
			case !enabled:
				return dim(s)
			case col == 0:
				return cyan(s)
			case col == statusCol:
				return green(s)
			case col == noteCol:
				return dim(s)
			}
			return s
		}))
	}
}

// listFilter holds `alm ls --filter key=value` terms. Values for the same key
// are alternatives (OR); different keys must all match (AND), like docker.
type listFilter map[string][]string

var filterKeys = []string{"name", "type", "status", "command", "note"}

func parseListFilter(terms []string) (listFilter, error) {
	f := listFilter{}
	for _, t := range terms {
		k, v, ok := strings.Cut(t, "=")
		if !ok { // a bare word filters by name
			k, v = "name", t
		}
		k = strings.ToLower(strings.TrimSpace(k))
		if k == "comment" || k == "description" {
			k = "note"
		}
		if !slices.Contains(filterKeys, k) {
			return nil, fmt.Errorf("unknown filter %q (use %s)", k, strings.Join(filterKeys, ", "))
		}
		v = strings.TrimSpace(v)
		switch k {
		case "type":
			if !slices.Contains([]string{"alias", "script", "linked"}, v) {
				return nil, fmt.Errorf("type filter takes alias, script or linked (got %q)", v)
			}
		case "status":
			if !slices.Contains([]string{"enabled", "disabled"}, v) {
				return nil, fmt.Errorf("status filter takes enabled or disabled (got %q)", v)
			}
		}
		f[k] = append(f[k], v)
	}
	return f, nil
}

// textMatch: a glob when the pattern has * ? or [, otherwise a substring.
// Case-insensitive.
func textMatch(pattern, s string) bool {
	pattern, s = strings.ToLower(pattern), strings.ToLower(s)
	if strings.ContainsAny(pattern, "*?[") {
		ok, err := path.Match(pattern, s)
		return err == nil && ok
	}
	return strings.Contains(s, pattern)
}

func (f listFilter) match(a Alias) bool {
	for key, values := range f {
		any := false
		for _, v := range values {
			switch key {
			case "name":
				any = textMatch(v, a.Name)
			case "type":
				t := aliasType(a)
				any = t == v || (v == "script" && t == "linked")
			case "status":
				any = (v == "enabled") == a.Enabled
			case "command":
				any = textMatch(v, a.Command) || (a.Script != nil && textMatch(v, a.scriptFile()))
			case "note":
				any = textMatch(v, a.Description)
			}
			if any {
				break
			}
		}
		if !any {
			return false
		}
	}
	return true
}

// takeRepeated removes every `-f X`, `--filter X` and `--filter=X` from args.
func takeRepeated(args []string, names ...string) (values, rest []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			rest = append(rest, args[i:]...)
			break
		}
		matched := false
		for _, n := range names {
			if a == n && i+1 < len(args) {
				values = append(values, args[i+1])
				i++
				matched = true
			} else if v, ok := strings.CutPrefix(a, n+"="); ok {
				values = append(values, v)
				matched = true
			}
			if matched {
				break
			}
		}
		if !matched {
			rest = append(rest, a)
		}
	}
	return values, rest
}

// listRow is what `alm ls --format` templates see: {{.Name}}, {{.Type}}, …
type listRow struct {
	Name, Type, Status, Command, Note, Path, Created, Updated string
}

var listHeaders = listRow{Name: "ALIAS", Type: "TYPE", Status: "STATUS", Command: "COMMAND", Note: "NOTE", Path: "PATH", Created: "CREATED", Updated: "UPDATED"}

func toRow(a Alias) listRow {
	r := listRow{Name: a.Name, Type: aliasType(a), Status: "enabled", Command: a.Command, Note: a.Description,
		Created: formatTime(a.CreatedAt, false), Updated: formatTime(a.UpdatedAt, false)}
	if !a.Enabled {
		r.Status = "disabled"
	}
	if a.Script != nil {
		r.Path = a.scriptFile()
		r.Command = tildePath(r.Path)
	}
	return r
}

// printFormat renders aliases with a docker-style --format:
//
//	json                       one JSON object per line
//	table {{.Name}}\t{{.Type}}  header row + aligned columns
//	{{.Name}}: {{.Command}}    a Go template per alias
func printFormat(items []Alias, format string) error {
	if format == "json" {
		enc := json.NewEncoder(os.Stdout)
		enc.SetEscapeHTML(false)
		for _, a := range items {
			if err := enc.Encode(toRow(a)); err != nil {
				return err
			}
		}
		return nil
	}
	format = strings.NewReplacer(`\t`, "\t", `\n`, "\n").Replace(format)
	table := false
	if rest, ok := strings.CutPrefix(format, "table"); ok && (rest == "" || rest[0] == ' ' || rest[0] == '\t') {
		table, format = true, strings.TrimLeft(rest, " ")
		if format == "" {
			format = "{{.Name}}\t{{.Type}}\t{{.Command}}\t{{.Note}}"
		}
	}
	tmpl, err := template.New("format").Option("missingkey=error").Funcs(template.FuncMap{
		"upper": strings.ToUpper, "lower": strings.ToLower, "trunc": func(n int, s string) string { return truncate(s, n) },
		"json": func(v any) string { b, _ := json.Marshal(v); return string(b) },
	}).Parse(format)
	if err != nil {
		return fmt.Errorf("--format: %v", err)
	}
	var out io.Writer = os.Stdout
	var tw *tabwriter.Writer
	if table {
		tw = tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
		out = tw
		if err := tmpl.Execute(out, listHeaders); err != nil {
			return fmt.Errorf("--format: %v", err)
		}
		fmt.Fprintln(out)
	}
	for _, a := range items {
		if err := tmpl.Execute(out, toRow(a)); err != nil {
			if strings.Contains(err.Error(), "can't evaluate field") {
				return fmt.Errorf("--format: %v (fields: .Name .Type .Status .Command .Note .Path .Created .Updated)", err)
			}
			return fmt.Errorf("--format: %v", err)
		}
		fmt.Fprintln(out)
	}
	if tw != nil {
		return tw.Flush()
	}
	return nil
}
