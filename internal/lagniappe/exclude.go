package lagniappe

import (
	"path"
	"strconv"
	"strings"
)

// Exclude leaves out of a diff every file whose old or new path matches one of the globs
// (REQ-EXC-001, REQ-EXC-004). It returns the diff that is left, the path of each file left out
// (the new path of a renamed file, REQ-EXC-005) and how many files are left.
func Exclude(diff string, globs []string) (kept string, excluded []string, left int) {
	var b strings.Builder
	for _, s := range splitDiff(diff) {
		if !s.file {
			b.WriteString(s.text)
			continue
		}
		if matchesAny(globs, s.old) || matchesAny(globs, s.new) {
			p := s.new
			if p == "" {
				p = s.old // a deleted file has no new path
			}
			excluded = append(excluded, p)
			continue
		}
		b.WriteString(s.text)
		left++
	}
	return b.String(), excluded, left
}

func matchesAny(globs []string, file string) bool {
	for _, g := range globs {
		if Matches(g, file) {
			return true
		}
	}
	return false
}

// Matches reports whether a glob matches a file's slash-separated path, relative to the
// repository (REQ-EXC-003): `*` stays within one folder, a glob with no `/` matches a file name
// in any folder, and a glob ending in `/` matches every file at any depth under that folder,
// counted from the top level.
func Matches(glob, file string) bool {
	if glob == "" || file == "" {
		return false
	}
	if !strings.Contains(glob, "/") {
		ok, _ := path.Match(glob, path.Base(file))
		return ok
	}
	if !strings.HasSuffix(glob, "/") {
		ok, _ := path.Match(glob, file)
		return ok
	}
	folders := strings.Split(strings.TrimSuffix(glob, "/"), "/")
	parts := strings.Split(file, "/")
	if len(parts) <= len(folders) {
		return false
	}
	for i, f := range folders {
		if ok, _ := path.Match(f, parts[i]); !ok {
			return false
		}
	}
	return true
}

// section is one file's part of a diff, or text that belongs to no file (what comes before the
// first file).
type section struct {
	text     string
	file     bool
	old, new string // "" when the file didn't exist on that side, or the path is unknown
}

// splitDiff cuts a unified diff into one section per file. A file starts at a `diff ` or
// `Index: ` line, or at a `---`/`+++` pair when the section so far already has one. Hunk bodies
// are counted through, so a removed line that reads `--- x` isn't taken for a header.
func splitDiff(diff string) []section {
	lines := strings.SplitAfter(diff, "\n")
	var starts []int
	oldLeft, newLeft := 0, 0
	open, paired := false, false // a file section is open; it has its ---/+++ pair
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if oldLeft > 0 || newLeft > 0 {
			switch {
			case strings.HasPrefix(l, "\\"):
				continue
			case strings.HasPrefix(l, "-"):
				oldLeft--
				continue
			case strings.HasPrefix(l, "+"):
				newLeft--
				continue
			case strings.HasPrefix(l, " ") || strings.TrimRight(l, "\r\n") == "":
				oldLeft--
				newLeft--
				continue
			}
			oldLeft, newLeft = 0, 0 // not a hunk line: the hunk ended early
		}
		switch {
		case strings.HasPrefix(l, "@@ "):
			oldLeft, newLeft = hunkSizes(l)
		case strings.HasPrefix(l, "diff ") || strings.HasPrefix(l, "Index: "):
			starts = append(starts, i)
			open, paired = true, false
		case strings.HasPrefix(l, "--- ") && i+1 < len(lines) && strings.HasPrefix(lines[i+1], "+++ "):
			if !open || paired {
				starts = append(starts, i)
			}
			open, paired = true, true
			i++
		}
	}

	var out []section
	if len(starts) == 0 || starts[0] > 0 {
		end := len(lines)
		if len(starts) > 0 {
			end = starts[0]
		}
		if text := strings.Join(lines[:end], ""); text != "" {
			out = append(out, section{text: text})
		}
	}
	for n, start := range starts {
		end := len(lines)
		if n+1 < len(starts) {
			end = starts[n+1]
		}
		s := section{text: strings.Join(lines[start:end], ""), file: true}
		s.old, s.new = filePaths(lines[start:end])
		out = append(out, s)
	}
	return out
}

// hunkSizes reads the line counts from a hunk header such as `@@ -3,7 +3,9 @@`.
func hunkSizes(l string) (old, new int) {
	f := strings.Fields(l)
	if len(f) < 3 {
		return 0, 0
	}
	size := func(r string) int {
		_, n, ok := strings.Cut(r, ",")
		if !ok {
			return 1
		}
		v, err := strconv.Atoi(n)
		if err != nil || v < 0 {
			return 0
		}
		return v
	}
	return size(f[1]), size(f[2])
}

// filePaths finds a file section's old and new paths in its header lines: the `diff --git`
// line (all a binary or mode-only change has), then `rename from`/`rename to` and `---`/`+++`.
func filePaths(lines []string) (old, new string) {
	for _, l := range lines {
		l = strings.TrimRight(l, "\r\n")
		switch {
		case strings.HasPrefix(l, "@@ "):
			return old, new
		case strings.HasPrefix(l, "diff --git "):
			old, new = gitHeaderPaths(strings.TrimPrefix(l, "diff --git "))
		case strings.HasPrefix(l, "rename from "):
			old = diffPath(strings.TrimPrefix(l, "rename from "), "")
		case strings.HasPrefix(l, "rename to "):
			new = diffPath(strings.TrimPrefix(l, "rename to "), "")
		case strings.HasPrefix(l, "--- "):
			old = diffPath(strings.TrimPrefix(l, "--- "), "a/")
		case strings.HasPrefix(l, "+++ "):
			new = diffPath(strings.TrimPrefix(l, "+++ "), "b/")
		}
	}
	return old, new
}

// gitHeaderPaths reads `a/OLD b/NEW` from a `diff --git` line. Paths may hold spaces, so an
// unquoted pair is first read as the same path twice, which is what every change but a rename
// has (and a rename names its paths on lines of their own).
func gitHeaderPaths(rest string) (old, new string) {
	if q, err := strconv.QuotedPrefix(rest); err == nil {
		return diffPath(q, "a/"), diffPath(strings.TrimSpace(rest[len(q):]), "b/")
	}
	if n := len(rest); n%2 == 1 && rest[n/2] == ' ' {
		if o, w := diffPath(rest[:n/2], "a/"), diffPath(rest[n/2+1:], "b/"); o == w {
			return o, w
		}
	}
	for _, sep := range []string{` b/`, ` "b/`} {
		if i := strings.Index(rest, sep); i >= 0 {
			return diffPath(rest[:i], "a/"), diffPath(rest[i+1:], "b/")
		}
	}
	return "", ""
}

// diffPath cleans a path as a diff writes it: unquoted, without what follows a tab (a
// timestamp), without the side's prefix, and "" for /dev/null.
func diffPath(s, prefix string) string {
	if strings.HasPrefix(s, `"`) {
		if u, err := strconv.Unquote(s); err == nil {
			s = u
		}
	} else if i := strings.IndexByte(s, '\t'); i >= 0 {
		s = s[:i]
	}
	if s == "/dev/null" {
		return ""
	}
	return strings.TrimPrefix(s, prefix)
}
