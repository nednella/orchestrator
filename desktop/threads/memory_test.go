package threads_test

import (
	"reflect"
	"testing"

	"github.com/nednella/orchestrator/desktop/threads"
	"github.com/nednella/orchestrator/internal/thread"
)

// Not parallel: it compares two samples of the test process's own memory, which other tests change.
func TestThreadsShowTheMemoryTheirProcessesHold(t *testing.T) {
	h := newHarness(t)
	s, err := h.Threads().Create(h.Threads().Current(), "work", "", 0, thread.Supervised)
	if err != nil {
		t.Fatal(err)
	}
	h.Threads().Refresh()
	h.Threads().SampleMemory()
	row, _ := h.Thread(s.ID)
	if row.Memory <= 0 {
		t.Errorf("row memory = %d, want the agent's", row.Memory)
	}
	m, ok := h.Rec.Last("memory").(threads.Memory)
	if !ok {
		t.Fatalf("memory event = %v", h.Rec.Last("memory"))
	}
	if m.Threads < row.Memory || m.App <= 0 || m.Total != m.App+m.Browsers+m.Threads || m.Machine <= m.Total {
		t.Errorf("memory = %+v with a thread holding %d", m, row.Memory)
	}
	if m != h.Threads().Memory() {
		t.Errorf("Memory() = %+v, want the last event %+v", h.Threads().Memory(), m)
	}
	// A sample that finds the figures where they were sends nothing. The thread is still starting, and a change of its
	// row sends the rows in between; a loaded machine may move a rounded figure between two samples. The test then has
	// nothing to say.
	sent, rows, before, held := h.Rec.Count("threads"), h.Rec.LastThreads(), h.Threads().Memory(), row.Memory
	h.Threads().SampleMemory()
	row, _ = h.Thread(s.ID)
	if n := h.Rec.Count("threads"); n != sent && reflect.DeepEqual(h.Rec.LastThreads(), rows) && h.Threads().Memory() == before && row.Memory == held {
		t.Errorf("a sample with the same figures sent the threads %d more times", n-sent)
	}

	if err := h.SettleThread(s.ID); err != nil {
		t.Fatal(err)
	}
	h.Threads().Refresh()
	h.Threads().SampleMemory()
	if row, _ := h.Thread(s.ID); row.Memory != 0 {
		t.Errorf("ended row memory = %d, want 0", row.Memory)
	}

	next, err := h.Threads().Create(h.Threads().Current(), "more work", "", 0, thread.Supervised)
	if err != nil {
		t.Fatal(err)
	}
	h.Threads().Refresh()
	h.Threads().SampleMemory()
	row, _ = h.Thread(next.ID)
	if m := h.Threads().Memory(); row.Memory <= 0 || m.Threads < row.Memory {
		t.Errorf("memory = %+v with a thread of a new tmux server holding %d", m, row.Memory)
	}
}

// Each thread's own figure is rounded up to a step above 0, so each row holds more than the row of its child.
func TestRowCountsItsDescendantsMemory(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	parent := talked(t, h)
	child := childOf(t, h, parent, "Helper", threads.WhereFolder)
	grandchild := childOf(t, h, child, "Checker", threads.WhereFolder)
	h.Threads().Refresh()
	h.Threads().SampleMemory()

	rows := map[string]int64{}
	for _, s := range h.Threads().List() {
		rows[s.ID] = s.Memory
	}
	if !(rows[parent.ID] > rows[child.ID] && rows[child.ID] > rows[grandchild.ID] && rows[grandchild.ID] > 0) {
		t.Errorf("memory of parent %d, child %d, grandchild %d; want each row above its child's", rows[parent.ID], rows[child.ID], rows[grandchild.ID])
	}
}
