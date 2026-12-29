package git

import (
	"bytes"
	"context"
	"errors"
	"os"
	"slices"
	"strings"
)

// maxIgnoredOutput caps one listing of ignored paths, room for about two
// million of them.
const maxIgnoredOutput = 256 << 20

// maxReachingPatterns caps the size of all patterns reachingPatterns writes out.
// A cloned repository brings the patterns and the ignored folders, and they
// multiply.
const maxReachingPatterns = 16 << 20

var errReachesTooFar = errors.New("the **/ patterns reach into too many ignored folders")

// IgnoredMatching answers the ignored, untracked paths of the working copy that
// the patterns match as well. patterns is the content of a file in .gitignore
// syntax, read as if it stood in the root. A path with a trailing slash is a
// folder with everything below it. A nested repository is not looked into, but
// its folder can be in the answer.
//
// Into a folder that is ignored as a whole a pattern reaches only when it
// matches the folder, starts at the root with a name, or starts with `**/` and a
// name the folder's path holds. So neither `.env` nor `*/*/.env` takes a .env out
// of node_modules. Claude Code documents the same rule for `**/`.
func (r *Repo) IgnoredMatching(ctx context.Context, patterns []byte) ([]string, error) {
	lines := patternLines(patterns)
	if !slices.ContainsFunc(lines, func(l patternLine) bool { return !l.negated }) {
		return nil, nil
	}
	type listing struct {
		paths []string
		err   error
	}
	matching := make(chan listing, 1)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		paths, err := r.matchingPaths(ctx, patterns)
		matching <- listing{paths, err}
	}()
	ignored, err := r.ignoredPaths(ctx, "--exclude-standard")
	if err != nil {
		cancel()
		<-matching
		return nil, err
	}
	all := <-matching
	if all.err != nil {
		return nil, all.err
	}
	matched := make(map[string]bool, len(all.paths))
	for _, path := range all.paths {
		matched[path] = true
	}
	var out, closed []string
	for _, path := range ignored {
		switch {
		case coveredBy(matched, path):
			out = append(out, path)
		case strings.HasSuffix(path, "/"):
			closed = append(closed, path)
		}
	}
	reaching, err := reachingPatterns(ctx, lines, closed)
	if err != nil {
		return nil, err
	}
	if len(reaching) == 0 {
		return out, nil
	}
	inside, err := r.matchingPaths(ctx, reaching)
	if err != nil {
		return nil, err
	}
	folders := make(map[string]bool, len(closed))
	for _, folder := range closed {
		folders[folder] = true
	}
	for _, path := range inside {
		if coveredBy(folders, path) {
			out = append(out, path)
		}
	}
	return out, nil
}

func (r *Repo) matchingPaths(ctx context.Context, patterns []byte) ([]string, error) {
	file, err := os.CreateTemp("", "dev-cockpit-patterns-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(patterns)
	if err = errors.Join(err, file.Close()); err != nil {
		return nil, err
	}
	return r.ignoredPaths(ctx, "--exclude-from="+file.Name())
}

// ignoredPaths lists the untracked paths the given source of patterns ignores.
// Git also names a folder that is not ignored itself when everything in it is.
// Its content follows then, and the folder is left out here.
func (r *Repo) ignoredPaths(ctx context.Context, source string) ([]string, error) {
	c := *r
	c.timeout = WorktreeTimeout
	c.maxOutput = maxIgnoredOutput
	out, err := c.run(ctx, []string{"ls-files", "-z", "--others", "--ignored", "--directory", source}, nil)
	if err != nil {
		return nil, err
	}
	if len(out) >= maxIgnoredOutput {
		return nil, errors.New("git ls-files: too many ignored files")
	}
	paths := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	slices.Sort(paths)
	kept := paths[:0]
	for i, path := range paths {
		if path == "" || strings.HasSuffix(path, "/") && i+1 < len(paths) && strings.HasPrefix(paths[i+1], path) {
			continue
		}
		kept = append(kept, path)
	}
	return kept, nil
}

// coveredBy is whether set holds path or a folder above it.
func coveredBy(set map[string]bool, path string) bool {
	for i := range len(path) {
		if path[i] == '/' && set[path[:i+1]] {
			return true
		}
	}
	return set[path]
}

type patternLine struct {
	raw     []byte
	pattern string
	negated bool
}

// patternLines reads the lines of a .gitignore that hold a pattern, the way git
// cuts them. Of a repeated line only the last one counts, it decides anyway.
func patternLines(patterns []byte) []patternLine {
	var lines []patternLine
	for raw := range bytes.SplitSeq(bytes.TrimPrefix(patterns, []byte("\xef\xbb\xbf")), []byte("\n")) {
		raw = bytes.TrimSuffix(raw, []byte("\r"))
		pattern, _, _ := strings.Cut(string(raw), "\x00")
		for strings.HasSuffix(pattern, " ") && !endsEscaped(pattern) {
			pattern = pattern[:len(pattern)-1]
		}
		if pattern == "" || pattern[0] == '#' {
			continue
		}
		rest, negated := strings.CutPrefix(pattern, "!")
		lines = append(lines, patternLine{raw: raw, pattern: rest, negated: negated})
	}
	seen := make(map[string]bool, len(lines))
	kept := len(lines)
	for _, line := range slices.Backward(lines) {
		key := string(line.raw)
		if seen[key] {
			continue
		}
		seen[key] = true
		kept--
		lines[kept] = line
	}
	return lines[kept:]
}

// endsEscaped is whether a backslash escapes the last character.
func endsEscaped(s string) bool {
	body := s[:len(s)-1]
	return (len(body)-len(strings.TrimRight(body, `\`)))%2 == 1
}

// reachingPatterns narrows the patterns to those that reach into the folders,
// empty when none does. One that takes files out again always stays. A `**/`
// pattern is written out per folder it reaches, so it matches in no other.
func reachingPatterns(ctx context.Context, lines []patternLine, folders []string) ([]byte, error) {
	var out bytes.Buffer
	reaches := false
	for _, line := range lines {
		body := strings.TrimSuffix(line.pattern, "/")
		if line.negated {
			out.Write(line.raw)
			out.WriteByte('\n')
			continue
		}
		if !strings.Contains(body, "/") {
			continue
		}
		anywhere := strings.TrimPrefix(line.pattern, "/")
		if !strings.HasPrefix(anywhere, "**/") {
			if name, _ := literalStart(anywhere); name == "" {
				continue
			}
			reaches = reaches || len(folders) > 0
			out.WriteString("/" + anywhere + "\n")
			continue
		}
		for strings.HasPrefix(anywhere, "**/") {
			anywhere = anywhere[len("**/"):]
		}
		first, below, _ := strings.Cut(anywhere, "/")
		if below == "" {
			continue
		}
		name, whole := literalStart(first)
		if name == "" {
			continue
		}
		for _, folder := range folders {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if !strings.Contains(folder, name) {
				continue
			}
			above, held := "/", false
			for n := range strings.SplitSeq(strings.TrimSuffix(folder, "/"), "/") {
				if n == name || !whole && strings.HasPrefix(n, name) {
					held = true
					out.WriteString(above + anywhere + "\n")
					if out.Len() > maxReachingPatterns {
						return nil, errReachesTooFar
					}
				}
				above += literalPattern(n) + "/"
			}
			if held {
				reaches = true
				out.WriteString(above + "**/" + anywhere + "\n")
			}
		}
	}
	if !reaches {
		return nil, nil
	}
	return out.Bytes(), nil
}

// literalStart is what a pattern spells out before its first wildcard, whole
// when it has none.
func literalStart(pattern string) (name string, whole bool) {
	var b strings.Builder
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '*', '?', '[':
			return b.String(), false
		case '\\':
			i++
			if i == len(pattern) {
				return b.String(), true
			}
		}
		b.WriteByte(pattern[i])
	}
	return b.String(), true
}

// literalPattern is a name as a pattern that matches it. A line break has no
// escape, `?` matches it.
func literalPattern(name string) string {
	return literal.Replace(name)
}

var literal = strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`, "\n", "?")
