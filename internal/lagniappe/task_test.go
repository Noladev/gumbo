package lagniappe

import "testing"

// Covers REQ-LGT-001, REQ-LGT-002, REQ-LGT-003.
func TestFindTask(t *testing.T) {
	spec := "# Spec\r\n\r\n## TASK-2 notes\r\n\r\nA heading that names a task.\r\n\r\n" +
		"### Milestone 1: Import\r\n\r\nRead.\r\n\r\n#### Detail\r\n\r\nStill milestone 1.\r\n\r\n" +
		"### Milestone 10\r\n\r\nTen.\r\n\r\n```\r\n## Milestone 3\r\n```\r\n\r\n" +
		"## Tasks\r\n\r\n- [x] **TASK-1**: First. Covers: REQ-1\r\n  continued.\r\n- [ ] **TASK-2**: Second.\r\n"
	for _, c := range []struct {
		name, want string
		ok         bool
	}{
		{"TASK-1", "- [x] **TASK-1**: First. Covers: REQ-1", true},
		{"TASK-2", "- [ ] **TASK-2**: Second.", true}, // a task's ID wins over a heading
		{"Milestone 1", "### Milestone 1: Import\n\nRead.\n\n#### Detail\n\nStill milestone 1.", true},
		{"Milestone 10", "### Milestone 10\n\nTen.\n\n```\n## Milestone 3\n```", true},
		{"Milestone", "### Milestone 1: Import\n\nRead.\n\n#### Detail\n\nStill milestone 1.", true}, // the first heading
		{"Milestone 3", "", false}, // inside a code fence
		{"Mile", "", false},        // not followed by a colon or a space
		{"TASK-3", "", false},
		{"", "", false},
	} {
		got, ok := FindTask(spec, c.name)
		if ok != c.ok || got != c.want {
			t.Errorf("FindTask(%q) = %q, %v; want %q, %v", c.name, got, ok, c.want, c.ok)
		}
	}
}
