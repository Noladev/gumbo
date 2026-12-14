package lagniappe

import "strings"

// FindTask returns the part of a spec that a diff builds, named by a person with
// `--task NAME` (SPEC-gumbo-lagniappe-task). It looks first for a task whose ID is name in the
// spec's `## Tasks` section and returns that task's line (REQ-LGT-001). Failing that, it returns
// the first heading whose text is name, or starts with name and a colon or a space, with the
// text under it up to the next heading of the same or a higher level (REQ-LGT-002). It reports
// false when neither matches (REQ-LGT-003). Lines inside code fences are never headings.
func FindTask(spec, name string) (string, bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", false
	}
	lines := strings.Split(strings.ReplaceAll(spec, "\r\n", "\n"), "\n")
	levels := headingLevels(lines)

	// A task by ID, in the `## Tasks` section.
	inTasks, tasksLevel := false, 0
	for i, l := range lines {
		if lv := levels[i]; lv > 0 {
			if inTasks && lv <= tasksLevel {
				inTasks = false
			}
			if !inTasks && headingText(l) == "Tasks" {
				inTasks, tasksLevel = true, lv
			}
			continue
		}
		if inTasks && taskID(l) == name {
			return strings.TrimSpace(l), true
		}
	}

	// A heading.
	for i, l := range lines {
		lv := levels[i]
		if lv == 0 {
			continue
		}
		text := headingText(l)
		if text != name && !strings.HasPrefix(text, name+":") && !strings.HasPrefix(text, name+" ") {
			continue
		}
		end := len(lines)
		for j := i + 1; j < len(lines); j++ {
			if levels[j] > 0 && levels[j] <= lv {
				end = j
				break
			}
		}
		return strings.TrimSpace(strings.Join(lines[i:end], "\n")), true
	}
	return "", false
}

// headingLevels gives each line's ATX heading level, or 0 for a line that isn't a heading,
// including every line inside a code fence.
func headingLevels(lines []string) []int {
	levels := make([]int, len(lines))
	fence := ""
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if fence != "" {
			if strings.HasPrefix(t, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fence = t[:3]
			continue
		}
		if len(l)-len(strings.TrimLeft(l, " ")) > 3 {
			continue // indented code
		}
		n := len(t) - len(strings.TrimLeft(t, "#"))
		if n >= 1 && n <= 6 && (len(t) == n || t[n] == ' ' || t[n] == '\t') {
			levels[i] = n
		}
	}
	return levels
}

// headingText is a heading line's text, without its markers.
func headingText(line string) string {
	t := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "#"))
	return strings.TrimSpace(strings.TrimRight(t, "#"))
}

// taskID is the ID that opens a task list item, as in `- [ ] **TASK-1**: ...`, or "".
func taskID(line string) string {
	t := strings.TrimSpace(line)
	if len(t) < 2 || (t[0] != '-' && t[0] != '*' && t[0] != '+') || t[1] != ' ' {
		return ""
	}
	t = strings.TrimSpace(t[2:])
	for _, box := range []string{"[ ]", "[x]", "[X]"} {
		t = strings.TrimSpace(strings.TrimPrefix(t, box))
	}
	f := strings.Fields(t)
	if len(f) == 0 {
		return ""
	}
	id := strings.TrimRight(f[0], ":")
	id = strings.Trim(id, "*_`")
	return strings.TrimRight(id, ":")
}
