package lagniappe

import (
	"fmt"
	"path"
	"strconv"
	"strings"
)

// CheckGlob reports whether an --exclude glob can be used at all.
func CheckGlob(glob string) error {
	if strings.Trim(glob, "/") == "" {
		return fmt.Errorf("glob %q names nothing", glob)
	}
	if _, err := path.Match(glob, ""); err != nil {
		return fmt.Errorf("glob %q is malformed", glob)
	}
	return nil
}

// Excluded reports whether a path relative to the repository (with forward slashes) matches a
// glob (REQ-EXC-003): `*` stays within one folder, a glob with no `/` matches a file name in
// any folder, and a glob ending in `/` matches every file at any depth under that folder,
// counted from the repository's top level.
func Excluded(glob, file string) bool {
	if folder, ok := strings.CutSuffix(glob, "/"); ok {
		want, have := strings.Split(folder, "/"), strings.Split(file, "/")
		if len(have) <= len(want) {
			return false
		}
		for i, g := range want {
			if ok, _ := path.Match(g, have[i]); !ok {
				return false
			}
		}
		return true
	}
	if !strings.Contains(glob, "/") {
		file = path.Base(file)
	}
	ok, _ := path.Match(glob, file)
	return ok
}

// Exclude drops from a git diff every file whose old or new path matches one of the globs
// (REQ-EXC-001, REQ-EXC-004). It returns the diff that is left, the paths left out (the new
// path of a renamed file, REQ-EXC-005) and how many files remain.
func Exclude(diff string, globs []string) (kept string, left []string, remaining int) {
	var b strings.Builder
	flush := func(section []string) {
		if len(section) == 0 {
			return
		}
		if strings.HasPrefix(section[0], fileHeader) {
			oldPath, newPath := filePaths(section)
			for _, g := range globs {
				if Excluded(g, oldPath) || Excluded(g, newPath) {
					left = append(left, newPath)
					return
				}
			}
			remaining++
		}
		for _, l := range section {
			b.WriteString(l)
		}
	}
	var section []string
	for _, line := range strings.SplitAfter(diff, "\n") {
		if strings.HasPrefix(line, fileHeader) {
			flush(section)
			section = nil
		}
		section = append(section, line)
	}
	flush(section)
	return b.String(), left, remaining
}

const fileHeader = "diff --git "

// filePaths reads one file's old and new paths from its section of a git diff. A file that was
// added or deleted has the same path for both.
func filePaths(section []string) (oldPath, newPath string) {
	oldPath, newPath = headerPaths(strings.TrimRight(strings.TrimPrefix(section[0], fileHeader), "\r\n"))
	for _, line := range section[1:] {
		line = strings.TrimRight(line, "\r\n")
		if strings.HasPrefix(line, "@@") {
			break // the content starts here; its lines can look like anything
		}
		switch {
		case strings.HasPrefix(line, "rename from "):
			oldPath = unquote(strings.TrimPrefix(line, "rename from "))
		case strings.HasPrefix(line, "rename to "):
			newPath = unquote(strings.TrimPrefix(line, "rename to "))
		case strings.HasPrefix(line, "copy from "):
			oldPath = unquote(strings.TrimPrefix(line, "copy from "))
		case strings.HasPrefix(line, "copy to "):
			newPath = unquote(strings.TrimPrefix(line, "copy to "))
		case strings.HasPrefix(line, "--- "):
			if p := sidePath(strings.TrimPrefix(line, "--- "), "a/"); p != "" {
				oldPath = p
			}
		case strings.HasPrefix(line, "+++ "):
			if p := sidePath(strings.TrimPrefix(line, "+++ "), "b/"); p != "" {
				newPath = p
			}
		}
	}
	if oldPath == "" {
		oldPath = newPath
	}
	if newPath == "" {
		newPath = oldPath
	}
	return oldPath, newPath
}

// headerPaths splits the `a/old b/new` of a `diff --git` line. Without quotes the split is only
// certain when both paths are the same, which is every case that has no rename lines to go by.
func headerPaths(rest string) (oldPath, newPath string) {
	var a, b string
	switch {
	case strings.HasPrefix(rest, `"`):
		q, err := strconv.QuotedPrefix(rest)
		if err != nil {
			return "", ""
		}
		a, b = q, strings.TrimSpace(rest[len(q):])
	case strings.HasSuffix(rest, `"`):
		i := strings.Index(rest, ` "`)
		if i < 0 {
			return "", ""
		}
		a, b = rest[:i], rest[i+1:]
	default:
		if half := len(rest) / 2; len(rest) >= 3 && len(rest)%2 == 1 && rest[half] == ' ' && rest[:half][1:] == rest[half+1:][1:] {
			a, b = rest[:half], rest[half+1:]
		} else if i := strings.Index(rest, " b/"); i >= 0 {
			a, b = rest[:i], rest[i+1:]
		} else {
			return "", ""
		}
	}
	return strings.TrimPrefix(unquote(a), "a/"), strings.TrimPrefix(unquote(b), "b/")
}

// sidePath reads the path from a `---` or `+++` line, or "" for /dev/null.
func sidePath(s, prefix string) string {
	if i := strings.IndexByte(s, '\t'); i >= 0 {
		s = s[:i] // git ends a path that has spaces with a tab
	}
	if s == "/dev/null" {
		return ""
	}
	return strings.TrimPrefix(unquote(s), prefix)
}

// unquote undoes git's C-style quoting of unusual paths.
func unquote(s string) string {
	if strings.HasPrefix(s, `"`) {
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
	}
	return s
}
