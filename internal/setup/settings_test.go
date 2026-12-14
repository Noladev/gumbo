package setup

import (
	"slices"
	"strings"
	"testing"
)

// freshSettings is a new repository on GitHub's defaults: every merge method on, merged branches
// kept, and the security features off. Token permissions are the older, writable default.
func freshSettings() Settings {
	return Settings{AllowMergeCommit: true, AllowSquashMerge: true, AllowRebaseMerge: true,
		WorkflowPermissions: "write", WorkflowsApprovePRs: true}
}

// SPEC-gumbo-setup-settings SCN-001.
// covers REQ-SST-001, REQ-SST-002, REQ-SST-003, REQ-SST-004, REQ-SST-005, REQ-SST-006,
// REQ-SST-007, REQ-SST-008, REQ-SST-009, REQ-SST-013
func TestSettingsFreshPublicRepository(t *testing.T) {
	f := &fakeForge{repo: publicRepo(), writers: []string{"ana", "ben"}, checks: []string{"test"}, settings: freshSettings()}

	out, code := run(t, f, true)
	if code != 0 {
		t.Fatalf("apply exited %d:\n%s", code, out)
	}
	// REQ-SST-001, 002, 003, 004, 005, 006, 007, 013 and 008, in that order.
	steps := []string{
		"delete head branches after they are merged",
		"turn merge commits off, to match the ruleset's linear history",
		"make workflow tokens read-only by default",
		"stop workflows from creating or approving pull requests",
		"turn on Dependabot alerts",
		"turn on Dependabot security updates",
		"turn on secret scanning",
		"turn on push protection for secret scanning",
		"turn on private vulnerability reporting",
	}
	for _, s := range steps { // REQ-SST-009: each one printed
		contains(t, out, "made: "+s)
	}
	want := Settings{DeleteBranchOnMerge: true, AllowSquashMerge: true, AllowRebaseMerge: true,
		WorkflowPermissions: "read", DependabotAlerts: true, SecurityUpdates: true,
		SecretScanning: true, PushProtection: true, PrivateReporting: true}
	if f.settings != want {
		t.Errorf("settings after apply:\n got %+v\nwant %+v", f.settings, want)
	}
	// Alerts before security updates, and secret scanning before its push protection.
	order := func(a, b Setting) {
		if slices.Index(f.changed, a) > slices.Index(f.changed, b) {
			t.Errorf("%s made after %s: %v", a, b, f.changed)
		}
	}
	order(DependabotAlertsOn, SecurityUpdatesOn)
	order(SecretScanningOn, PushProtectionOn)

	out, _ = run(t, f, false)
	contains(t, out, "repository settings are already in place")
	if strings.Contains(out, "planned changes to repository settings") {
		t.Errorf("planned setting changes after they were made:\n%s", out)
	}
}

// SPEC-gumbo-setup-settings SCN-002.
// covers REQ-SST-010, REQ-SST-011, REQ-SST-012, REQ-SST-014, REQ-SST-015
func TestSettingsNothingIsLoosened(t *testing.T) {
	squashOnly := Settings{AllowSquashMerge: true, WorkflowPermissions: "write", WorkflowsApprovePRs: true, DependabotAlerts: true}
	f := &fakeForge{repo: Repo{Name: "example/secret", Private: true, DefaultBranch: "main", RulesetsOffered: true},
		writers: []string{"ana"}, checks: []string{"test"}, settings: squashOnly}
	out, code := run(t, f, false)
	if code != 0 || len(f.changed) != 0 || f.settings != squashOnly || f.saves != 0 { // REQ-SST-010
		t.Fatalf("a plan changed something: exit %d, changes %v, settings %+v\n%s", code, f.changed, f.settings, out)
	}
	contains(t, out,
		"planned changes to repository settings:",
		"  - delete head branches after they are merged",
		"  - make workflow tokens read-only by default",
		"  - turn on Dependabot security updates",
		"in place: Dependabot alerts are on", // REQ-SST-014
		"in place: merge commits are off",
		// REQ-SST-012
		"not set up: secret scanning, push protection and private vulnerability reporting: "+
			"GitHub offers them free only on public repositories, and example/secret is private",
		"nothing changed")
	for _, bad := range []string{"turn on Dependabot alerts", "turn on secret scanning", "turn on push protection",
		"turn on private vulnerability reporting", "turn merge commits off"} {
		if strings.Contains(out, bad) {
			t.Errorf("planned %q:\n%s", bad, out)
		}
	}

	mergeOnly := Settings{AllowMergeCommit: true, WorkflowPermissions: "read"}
	g := &fakeForge{repo: publicRepo(), writers: []string{"ana", "ben"}, checks: []string{"test"}, settings: mergeOnly}
	out, _ = run(t, g, false)
	if len(g.changed) != 0 || g.settings != mergeOnly {
		t.Fatalf("a plan changed something: %v %+v", g.changed, g.settings)
	}
	contains(t, out, // REQ-SST-015
		"note: merge commits are the only merge method on, and the ruleset's linear history needs squash or rebase merges; "+
			"turning one on is left to the owner",
		"in place: workflow tokens are read-only by default")
	for _, bad := range []string{"merge commits off", "rebase merges on", "squash merges on", "turn on rebase", "turn on squash"} {
		if strings.Contains(out, bad) {
			t.Errorf("planned %q with merge commits the only method:\n%s", bad, out)
		}
	}
}

// REQ-SST-011, over every combination of settings: applying the plan never turns a merge
// method on, a safeguard off, or widens workflow token permissions.
// covers REQ-SST-011
func TestSettingsPlanNeverLoosens(t *testing.T) {
	for _, private := range []bool{false, true} {
		repo := publicRepo()
		repo.Private = private
		for bits := 0; bits < 1<<11; bits++ {
			on := func(i int) bool { return bits&(1<<i) != 0 }
			before := Settings{DeleteBranchOnMerge: on(0), AllowMergeCommit: on(1), AllowSquashMerge: on(2),
				AllowRebaseMerge: on(3), WorkflowsApprovePRs: on(4), DependabotAlerts: on(5), SecurityUpdates: on(6),
				SecretScanning: on(7), PushProtection: on(8), PrivateReporting: on(9), WorkflowPermissions: "write"}
			if on(10) {
				before.WorkflowPermissions = "read"
			}
			after := before
			for _, ch := range MakeSettingsPlan(repo, before).Changes {
				after.Apply(ch.Key)
			}
			loosened := (!before.AllowMergeCommit && after.AllowMergeCommit) ||
				(!before.AllowSquashMerge && after.AllowSquashMerge) ||
				(!before.AllowRebaseMerge && after.AllowRebaseMerge) ||
				(before.DeleteBranchOnMerge && !after.DeleteBranchOnMerge) ||
				(!before.WorkflowsApprovePRs && after.WorkflowsApprovePRs) ||
				(before.DependabotAlerts && !after.DependabotAlerts) ||
				(before.SecurityUpdates && !after.SecurityUpdates) ||
				(before.SecretScanning && !after.SecretScanning) ||
				(before.PushProtection && !after.PushProtection) ||
				(before.PrivateReporting && !after.PrivateReporting) ||
				(before.WorkflowPermissions == "read" && after.WorkflowPermissions != "read")
			if loosened {
				t.Fatalf("private %v: plan loosened %+v to %+v", private, before, after)
			}
			// Merge commits go only while another merge method stays on.
			if before.AllowMergeCommit && !after.AllowMergeCommit && !after.AllowSquashMerge && !after.AllowRebaseMerge {
				t.Fatalf("plan left no merge method on: %+v", before)
			}
		}
	}
}
