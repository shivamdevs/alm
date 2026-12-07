package main

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// Completion specs for script aliases.
//
// A script can declare its completions with comment directives:
//
//	# alm:complete: start[Start the server] stop restart --verbose
//	# alm:complete start: --port --detach
//	# alm:complete --port: 3000 8080
//	# alm:complete logs: @cmd docker ps --format '{{.Names}}'
//	# alm:complete deploy *: @files
//
// The part before the colon is the context: empty for the first argument, a
// subcommand path (`*` matches any word) for words after it, or a single flag
// for that flag's value. Candidates are words with an optional [description],
// or @files, @dirs, or @cmd <shell command> (one candidate per output line,
// optionally "word<TAB>description").
//
// Without directives, alm infers subcommands and flags from `case "$1" in`
// blocks (nested ones become sub-subcommands) and from getopts.

type candidate struct{ Word, Desc string }

type compRule struct {
	Ctx         []string
	Cands       []candidate
	Files, Dirs bool
	Cmds        []string
}

type compSpec struct {
	Rules    []compRule
	Inferred bool
}

func (r compRule) isFlagCtx() bool { return len(r.Ctx) == 1 && strings.HasPrefix(r.Ctx[0], "-") }

var directiveRe = regexp.MustCompile(`^\s*#+\s*alm:complete\b(.*)$`)

// specFor returns the declared spec of a script, or an inferred one.
func specFor(src string) compSpec {
	if s := parseDirectives(src); len(s.Rules) > 0 {
		return s
	}
	s := inferSpec(src)
	s.Inferred = true
	return s
}

func parseDirectives(src string) compSpec {
	var spec compSpec
	sc := bufio.NewScanner(strings.NewReader(src))
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		m := directiveRe.FindStringSubmatch(sc.Text())
		if m == nil {
			continue
		}
		rest := strings.TrimSpace(m[1])
		ctx, items := "", rest
		if i := indexOutsideBrackets(rest, ':'); i >= 0 {
			ctx, items = rest[:i], rest[i+1:]
		}
		r := compRule{Ctx: strings.Fields(ctx)}
		if len(r.Ctx) == 1 && strings.HasPrefix(r.Ctx[0], "-") {
			r.Ctx[0] = strings.TrimSuffix(r.Ctx[0], "=") // `-m=:` and `-m:` mean the same
		}
		parseItems(items, &r)
		spec.Rules = append(spec.Rules, r)
	}
	return spec
}

func indexOutsideBrackets(s string, ch byte) int {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '[':
			depth++
		case ']':
			if depth > 0 {
				depth--
			}
		case ch:
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// parseItems tokenises `a b[desc] "c d" @files @cmd …` into r.
func parseItems(s string, r *compRule) {
	for {
		s = strings.TrimLeft(s, " \t")
		if s == "" {
			return
		}
		if rest, ok := strings.CutPrefix(s, "@cmd"); ok && (rest == "" || rest[0] == ' ' || rest[0] == '\t') {
			if c := strings.TrimSpace(rest); c != "" {
				r.Cmds = append(r.Cmds, c)
			}
			return
		}
		var word string
		if s[0] == '"' || s[0] == '\'' {
			if j := strings.IndexByte(s[1:], s[0]); j >= 0 {
				word, s = s[1:1+j], s[2+j:]
			} else {
				word, s = s[1:], ""
			}
		} else {
			j := strings.IndexAny(s, " \t[")
			if j < 0 {
				j = len(s)
			}
			word, s = s[:j], s[j:]
		}
		desc := ""
		if strings.HasPrefix(s, "[") {
			if j := strings.IndexByte(s, ']'); j >= 0 {
				desc, s = s[1:j], s[j+1:]
			} else {
				desc, s = s[1:], ""
			}
		}
		switch word {
		case "@files":
			r.Files = true
		case "@dirs":
			r.Dirs = true
		case "":
		default:
			r.Cands = append(r.Cands, candidate{word, strings.TrimSpace(desc)})
		}
	}
}

var (
	caseArgRe = regexp.MustCompile(`\bcase\s+"?\$\{?([12])(?:[:}][^"\s]*)?"?\s+in\b`)
	caseAnyRe = regexp.MustCompile(`(^|[\s;(])case\s+.*\s+in(\s|$)`)
	esacRe    = regexp.MustCompile(`(^|[\s;])esac\b`)
	armRe     = regexp.MustCompile(`^\(?\s*([^()\s#][^()#]*?)\s*\)(.*)$`)
	armWordRe = regexp.MustCompile(`^-{0,2}[A-Za-z0-9][A-Za-z0-9_.:+@%=-]*$`)
	getoptsRe = regexp.MustCompile(`\bgetopts\s+["']?:?([A-Za-z0-9:]+)`)
	commentRe = regexp.MustCompile(`#\s*(.+)$`)
)

// inferSpec reads subcommands and flags out of common shell idioms.
func inferSpec(src string) compSpec {
	root := compRule{}
	sub := map[string]*compRule{}
	var subOrder []string
	seen := map[string]bool{}
	add := func(r *compRule, c candidate) {
		key := strings.Join(r.Ctx, " ") + "\x00" + c.Word
		if seen[key] {
			return
		}
		seen[key] = true
		r.Cands = append(r.Cands, c)
	}

	type frame struct {
		tracked bool     // a case on $1/$2 we collect arms from
		parent  []string // arm words of the enclosing tracked case, for nested ones
		arm     []string // current arm's words
	}
	var stack []frame

	for _, raw := range strings.Split(src, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if m := getoptsRe.FindStringSubmatch(line); m != nil {
			for _, ch := range strings.ReplaceAll(m[1], ":", "") {
				add(&root, candidate{"-" + string(ch), ""})
			}
		}
		if caseAnyRe.MatchString(line) {
			f := frame{}
			if caseArgRe.MatchString(line) {
				f.tracked = true
				// A case nested inside an arm of a tracked case is that arm's subcommands.
				for i := len(stack) - 1; i >= 0; i-- {
					if stack[i].tracked {
						f.parent = stack[i].arm
						break
					}
				}
			}
			stack = append(stack, f)
			// `case x in a) …` on one line: fall through to arm parsing of the rest.
			if idx := strings.Index(line, " in "); idx >= 0 {
				line = strings.TrimSpace(line[idx+4:])
			} else {
				continue
			}
		}
		if len(stack) == 0 {
			continue
		}
		top := &stack[len(stack)-1]
		if esacRe.MatchString(line) && !armRe.MatchString(line) {
			stack = stack[:len(stack)-1]
			continue
		}
		if !top.tracked {
			if esacRe.MatchString(line) {
				stack = stack[:len(stack)-1]
			}
			continue
		}
		m := armRe.FindStringSubmatch(line)
		if m == nil {
			if esacRe.MatchString(line) {
				stack = stack[:len(stack)-1]
			}
			continue
		}
		var words []string
		ok := true
		for _, alt := range strings.Split(m[1], "|") {
			alt = strings.Trim(strings.TrimSpace(alt), `"'`)
			alt = strings.TrimSuffix(alt, "*") // `-m=*)` → -m=
			if !armWordRe.MatchString(alt) || (strings.HasSuffix(m[1], "*") && !strings.HasSuffix(alt, "=")) {
				ok = false
				break
			}
			words = append(words, alt)
		}
		if !ok {
			if p := strings.TrimSpace(m[1]); p == "*" || p == "?" {
				top.arm = nil // default arm
			}
			continue
		}
		top.arm = words
		desc := ""
		if c := commentRe.FindStringSubmatch(m[2]); c != nil {
			desc = strings.TrimSpace(c[1])
		}
		for _, w := range words {
			switch {
			case strings.HasPrefix(w, "-"):
				add(&root, candidate{w, desc})
			case len(top.parent) == 0:
				add(&root, candidate{w, desc})
			default:
				for _, p := range top.parent {
					if strings.HasPrefix(p, "-") {
						continue
					}
					r, ok := sub[p]
					if !ok {
						r = &compRule{Ctx: []string{p}}
						sub[p] = r
						subOrder = append(subOrder, p)
					}
					add(r, candidate{w, desc})
				}
			}
		}
		if esacRe.MatchString(m[2]) {
			stack = stack[:len(stack)-1]
		}
	}
	spec := compSpec{}
	if len(root.Cands) > 0 {
		spec.Rules = append(spec.Rules, root)
	}
	for _, p := range subOrder {
		spec.Rules = append(spec.Rules, *sub[p])
	}
	return spec
}

type completion struct {
	Cands       []candidate
	Files, Dirs bool
}

// complete returns candidates for the word being typed (cur), given the words
// already typed after the script name (prior).
func (s compSpec) complete(prior []string, cur string, env []string) completion {
	var out completion
	// 0. value glued to a flag: `-m=<TAB>` / `--port=80<TAB>`
	if i := strings.IndexByte(cur, '='); i > 0 && strings.HasPrefix(cur, "-") {
		flag := cur[:i]
		for _, r := range s.Rules {
			if r.isFlagCtx() && r.Ctx[0] == flag {
				for _, c := range append(append([]candidate{}, r.Cands...), runCmds(r.Cmds, env)...) {
					out.Cands = append(out.Cands, candidate{flag + "=" + c.Word, c.Desc})
				}
				return out
			}
		}
		return out
	}
	// 1. value of a flag: `--port <TAB>`
	if n := len(prior); n > 0 && strings.HasPrefix(prior[n-1], "-") {
		for _, r := range s.Rules {
			if r.isFlagCtx() && r.Ctx[0] == prior[n-1] {
				out.Cands = append(out.Cands, r.Cands...)
				out.Cands = append(out.Cands, runCmds(r.Cmds, env)...)
				out.Files, out.Dirs = r.Files, r.Dirs
				return out
			}
		}
	}
	// 2. deepest subcommand rule matching the positional words typed so far
	var pos []string
	for _, w := range prior {
		if !strings.HasPrefix(w, "-") {
			pos = append(pos, w)
		}
	}
	var root, best *compRule
	bestK := -1
	for i := range s.Rules {
		r := &s.Rules[i]
		if r.isFlagCtx() {
			continue
		}
		k := len(r.Ctx)
		if k == 0 {
			root = r
		}
		if k > len(pos) || k <= bestK || (k == 0 && len(pos) > 0) {
			continue
		}
		if matchCtx(r.Ctx, pos[:k]) {
			best, bestK = r, k
		}
	}
	split := func(cs []candidate) (flags, words []candidate) {
		for _, c := range cs {
			if strings.HasPrefix(c.Word, "-") {
				flags = append(flags, c)
			} else {
				words = append(words, c)
			}
		}
		return
	}
	var flags, words []candidate
	if best != nil {
		f, w := split(append(append([]candidate{}, best.Cands...), runCmds(best.Cmds, env)...))
		flags, words = f, w
		out.Files, out.Dirs = best.Files, best.Dirs
	}
	if root != nil && root != best {
		f, _ := split(root.Cands) // root flags are global
		flags = append(flags, f...)
	}
	if strings.HasPrefix(cur, "-") {
		return completion{Cands: flags}
	}
	out.Cands = words
	if len(words) == 0 && !out.Files && !out.Dirs {
		out.Files = true
	}
	return out
}

func matchCtx(ctx, words []string) bool {
	for i, c := range ctx {
		if c != "*" && c != words[i] {
			return false
		}
	}
	return true
}

// runCmds executes @cmd generators with a short timeout.
func runCmds(cmds []string, env []string) []candidate {
	if len(cmds) == 0 {
		return nil
	}
	sh := "sh"
	if runtime.GOOS == "windows" {
		if _, err := exec.LookPath("sh"); err != nil {
			if _, err := exec.LookPath("bash"); err != nil {
				return nil
			}
			sh = "bash"
		}
	}
	var out []candidate
	for _, c := range cmds {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		cmd := exec.CommandContext(ctx, sh, "-c", c)
		cmd.Env = append(os.Environ(), env...)
		cmd.Stderr = nil
		b, _ := cmd.Output()
		cancel()
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimRight(line, "\r")
			if strings.TrimSpace(line) == "" {
				continue
			}
			w, d, _ := strings.Cut(line, "\t")
			out = append(out, candidate{strings.TrimSpace(w), strings.TrimSpace(d)})
		}
	}
	return out
}
