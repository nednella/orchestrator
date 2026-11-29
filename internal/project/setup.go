package project

// NeedsSetup says whether the project lacks the queue sections that setting it up writes.
func (p Project) NeedsSetup() bool { return len(p.QueueSections) == 0 }

// SetUp gives a project with no queue sections a basic one: one Inbox section of every issue whose action is /work.
func (p *Project) SetUp() {
	if p.NeedsSetup() {
		p.QueueSections = []Section{{Name: "Inbox", Labels: []string{"*"}, Actions: []Action{{Name: "Work", Command: "/work {n}"}}}}
	}
}
