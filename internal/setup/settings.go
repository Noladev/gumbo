package setup

// Repository settings beyond the ruleset (SPEC-gumbo-setup-settings): merged branches deleted,
// merge methods in line with linear history, read-only workflow tokens, Dependabot alerts and
// security updates, and on a public repository secret scanning, push protection and private
// vulnerability reporting. Each setting moves only one way, towards the safe value, so a plan
// can't loosen what is already set (REQ-SST-011).

// Settings is what the forge says about the repository's settings.
type Settings struct {
	DeleteBranchOnMerge bool
	AllowMergeCommit    bool
	AllowSquashMerge    bool
	AllowRebaseMerge    bool
	WorkflowPermissions string // default permissions of a workflow's token: "read" or "write"
	WorkflowsApprovePRs bool   // workflows may create and approve pull requests
	DependabotAlerts    bool
	SecurityUpdates     bool // Dependabot security updates
	SecretScanning      bool
	PushProtection      bool // secret scanning push protection
	PrivateReporting    bool // private vulnerability reporting
}

// Setting names one setting change; each moves a setting towards its safe value only.
type Setting string

const (
	DeleteMergedBranches   Setting = "delete_branch_on_merge"
	MergeCommitsOff        Setting = "merge_commits_off"
	ReadOnlyWorkflowTokens Setting = "read_only_workflow_tokens"
	WorkflowsCantApprove   Setting = "workflows_cant_approve"
	DependabotAlertsOn     Setting = "dependabot_alerts"
	SecurityUpdatesOn      Setting = "dependabot_security_updates"
	SecretScanningOn       Setting = "secret_scanning"
	PushProtectionOn       Setting = "secret_scanning_push_protection"
	PrivateReportingOn     Setting = "private_vulnerability_reporting"
)

// Apply makes the change on s. It only ever moves a setting towards its safe value.
func (s *Settings) Apply(k Setting) {
	switch k {
	case DeleteMergedBranches:
		s.DeleteBranchOnMerge = true
	case MergeCommitsOff:
		s.AllowMergeCommit = false
	case ReadOnlyWorkflowTokens:
		s.WorkflowPermissions = "read"
	case WorkflowsCantApprove:
		s.WorkflowsApprovePRs = false
	case DependabotAlertsOn:
		s.DependabotAlerts = true
	case SecurityUpdatesOn:
		s.SecurityUpdates = true
	case SecretScanningOn:
		s.SecretScanning = true
	case PushProtectionOn:
		s.PushProtection = true
	case PrivateReportingOn:
		s.PrivateReporting = true
	}
}

// SettingChange is one planned setting change; each is one call to the forge.
type SettingChange struct {
	Key     Setting
	Summary string
}

// SettingsPlan is what setup would do to the repository's settings.
type SettingsPlan struct {
	Changes  []SettingChange // in the order they are made
	InPlace  []string        // planned settings already in place (REQ-SST-014)
	Notes    []string        // what setup leaves to the owner (REQ-SST-015)
	NotSetUp []string        // what setup doesn't set up, and why (REQ-SST-012)
}

// MakeSettingsPlan plans the repository's settings from what they are now.
func MakeSettingsPlan(repo Repo, s Settings) SettingsPlan {
	var p SettingsPlan
	want := func(done bool, k Setting, change, inPlace string) {
		if done {
			p.InPlace = append(p.InPlace, inPlace)
		} else {
			p.Changes = append(p.Changes, SettingChange{Key: k, Summary: change})
		}
	}

	// REQ-SST-001
	want(s.DeleteBranchOnMerge, DeleteMergedBranches,
		"delete head branches after they are merged", "head branches are deleted after they are merged")

	// REQ-SST-002, REQ-SST-015: merge commits go only when another method stays; setup never
	// turns a merge method on.
	switch {
	case s.AllowSquashMerge || s.AllowRebaseMerge:
		want(!s.AllowMergeCommit, MergeCommitsOff,
			"turn merge commits off, to match the ruleset's linear history", "merge commits are off")
	case s.AllowMergeCommit:
		p.Notes = append(p.Notes, "merge commits are the only merge method on, and the ruleset's linear history "+
			"needs squash or rebase merges; turning one on is left to the owner")
	}

	// REQ-SST-003, REQ-SST-004
	want(s.WorkflowPermissions == "read", ReadOnlyWorkflowTokens,
		"make workflow tokens read-only by default", "workflow tokens are read-only by default")
	want(!s.WorkflowsApprovePRs, WorkflowsCantApprove,
		"stop workflows from creating or approving pull requests", "workflows can't create or approve pull requests")

	// REQ-SST-005, REQ-SST-006: alerts come first, since security updates need them.
	want(s.DependabotAlerts, DependabotAlertsOn, "turn on Dependabot alerts", "Dependabot alerts are on")
	want(s.SecurityUpdates, SecurityUpdatesOn, "turn on Dependabot security updates", "Dependabot security updates are on")

	// REQ-SST-007, REQ-SST-013, REQ-SST-008, REQ-SST-012
	if repo.Private {
		p.NotSetUp = append(p.NotSetUp, "secret scanning, push protection and private vulnerability reporting: "+
			"GitHub offers them free only on public repositories, and "+repo.Name+" is private")
	} else {
		want(s.SecretScanning, SecretScanningOn, "turn on secret scanning", "secret scanning is on")
		want(s.PushProtection, PushProtectionOn, "turn on push protection for secret scanning", "push protection for secret scanning is on")
		want(s.PrivateReporting, PrivateReportingOn, "turn on private vulnerability reporting", "private vulnerability reporting is on")
	}
	return p
}
