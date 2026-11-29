package project

import "cmp"

// NeedsSetup says whether the project lacks the queue sections that setting it up writes.
func (p Project) NeedsSetup() bool { return len(p.QueueSections) == 0 }

// SetUp fills the keys of a basic orchestrator block that the project leaves empty: an issue's branch and one Inbox section of every issue whose action is /work.
func (p *Project) SetUp() {
	p.Branch = cmp.Or(p.Branch, "issue-{n}")
	if p.NeedsSetup() {
		p.QueueSections = []Section{{Name: "Inbox", Labels: []string{"*"}, Actions: []Action{{Name: "Work", Command: "/work {n}"}}}}
	}
}
