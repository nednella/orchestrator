package threads_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nednella/orchestrator/desktop/internal/apptest"
	"github.com/nednella/orchestrator/desktop/internal/media"
	"github.com/nednella/orchestrator/desktop/threads"
	chatlog "github.com/nednella/orchestrator/internal/chat"
)

var startImage = media.Image{Base64: startDot, Mime: "image/png"}

// imageLines are the user messages on the agent's stdin that carry an image.
func imageLines(t *testing.T, h *apptest.Harness, id string) []string {
	t.Helper()
	var out []string
	for _, line := range userLines(t, h, id) {
		if strings.Contains(line, `"media_type":"image/png"`) {
			out = append(out, line)
		}
	}
	return out
}

// loggedFiles are the files of the user events in the thread's chat log, in order.
func loggedFiles(t *testing.T, h *apptest.Harness, id string) [][]string {
	t.Helper()
	log, _ := hostFiles(h, id)
	events, err := chatlog.ReadLog(log, 0, chatlog.KindUser)
	if err != nil {
		t.Fatal(err)
	}
	var out [][]string
	for _, e := range events {
		out = append(out, e.Files)
	}
	return out
}

func inMediaOf(t *testing.T, h *apptest.Harness, id string, files []string) {
	t.Helper()
	ch, err := h.Threads().ChatOf(id)
	if err != nil || len(files) != 1 || filepath.Dir(files[0]) != ch.Media || !exists(files[0]) {
		t.Errorf("files = %v, %v; want one saved in %s", files, err, ch.Media)
	}
}

func TestNewThreadSendsItsImagesWithTheFirstMessage(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	slowOrigin(t, h, repoFixture(t, h), time.Second)
	s, err := h.NewThreadLaterWith("", "look at this", startImage)
	if err != nil {
		t.Fatal(err)
	}
	if s.Start != threads.Starting || s.FirstMessage != "look at this" || len(s.FirstFiles) != 1 {
		t.Fatalf("the row = %+v, want it starting with its message and image", s)
	}
	inMediaOf(t, h, s.ID, s.FirstFiles)
	eventually(t, "the thread to start", func() bool { row, _ := h.Thread(s.ID); return row.Start == "" })
	eventually(t, "the first message", func() bool { return len(imageLines(t, h, s.ID)) >= 1 })
	time.Sleep(300 * time.Millisecond)
	if lines := imageLines(t, h, s.ID); len(lines) != 1 || !strings.Contains(lines[0], "look at this") {
		t.Errorf("messages with an image = %v, want the first message once", lines)
	}
	if got := loggedFiles(t, h, s.ID); len(got) != 1 || len(got[0]) != 1 || got[0][0] != s.FirstFiles[0] {
		t.Errorf("the logged files = %v, want %v", got, s.FirstFiles)
	}
}

func TestNewThreadWithOnlyAnImageStarts(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s, err := h.NewThreadWith("", "", startImage)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the image", func() bool { return len(imageLines(t, h, s.ID)) == 1 })
	if s.Title == "" {
		t.Errorf("the title is blank")
	}
}

func TestNewThreadWithARefusedImageStartsNothing(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	_, err := h.NewThreadLaterWith("", "hi", media.Image{Base64: "not an image", Mime: "image/png"})
	if err == nil || err.Error() != "Image 1 could not be read" {
		t.Errorf("err = %v, want the refusal ChatSend gives", err)
	}
	if rows := h.Threads().List(); len(rows) != 0 {
		t.Errorf("rows = %+v, want none", rows)
	}
}

func TestIssueStartSendsItsImagesWithTheCommand(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s, err := h.StartIssueImages(7, "see the picture", startImage)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the message", func() bool { return len(imageLines(t, h, s.ID)) == 1 })
	if lines := imageLines(t, h, s.ID); !strings.Contains(lines[0], "/ship 7 see the picture") {
		t.Errorf("the message = %s, want the command and the prompt", lines[0])
	}
	if got := loggedFiles(t, h, s.ID); len(got) != 1 {
		t.Fatalf("the logged files = %v, want one message", got)
	} else {
		inMediaOf(t, h, s.ID, got[0])
	}
}

func TestIssueStartOfASettledThreadSendsItsImagesWithTheCommand(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s, err := h.StartIssue(7)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the command", func() bool { return len(userLines(t, h, s.ID)) == 1 })
	ended(t, h, s)

	got, err := h.StartIssueImages(7, "again", startImage)
	if err != nil || got.ID != s.ID {
		t.Fatalf("StartIssueImages = %+v, %v; want %s woken", got, err, s.ID)
	}
	eventually(t, "the message with the image", func() bool { return len(imageLines(t, h, s.ID)) == 1 })
	if lines := imageLines(t, h, s.ID); !strings.Contains(lines[0], "/ship 7 again") {
		t.Errorf("the message = %s", lines[0])
	}
	files := loggedFiles(t, h, s.ID)
	inMediaOf(t, h, s.ID, files[len(files)-1])
}

func TestIssueStartOfALiveThreadSendsNoImages(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	s, err := h.StartIssue(7)
	if err != nil {
		t.Fatal(err)
	}
	got, err := h.StartIssueImages(7, "more", startImage)
	if err != nil || got.ID != s.ID {
		t.Fatalf("StartIssueImages = %+v, %v; want the live thread back", got, err)
	}
	time.Sleep(300 * time.Millisecond)
	if lines := imageLines(t, h, s.ID); len(lines) != 0 {
		t.Errorf("a live thread got %v", lines)
	}
}

// Not parallel: it puts a fake tmux on the process PATH.
func TestRetryOfAStartSendsTheImageOnce(t *testing.T) {
	h := newHarness(t)
	repoFixture(t, h)
	tmux := newFakeTmux(t)
	tmux.fail(t, "new", true)

	s, err := h.NewThreadLaterWith("Tidy up", "clean the tests", startImage)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the start to fail", func() bool { row, _ := h.Thread(s.ID); return row.Start == threads.StartFailed })
	row, _ := h.Thread(s.ID)
	if row.FirstMessage != "clean the tests" || len(row.FirstFiles) != 1 || row.FirstFiles[0] != s.FirstFiles[0] {
		t.Errorf("the failed row = %+v, want its message and image kept", row)
	}
	tmux.fail(t, "new", false)
	if err := h.RetryThreadStart(s.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the retry to start the thread", func() bool { row, _ := h.Thread(s.ID); return row.Start == "" })
	eventually(t, "the image", func() bool { return len(imageLines(t, h, s.ID)) >= 1 })
	time.Sleep(300 * time.Millisecond)
	if lines := imageLines(t, h, s.ID); len(lines) != 1 {
		t.Errorf("messages with an image = %v, want one", lines)
	}
}

// Not parallel: it puts a fake tmux on the process PATH.
func TestQuitDuringTheStartKeepsTheImageForTheRetry(t *testing.T) {
	h := apptest.New(t)
	repoFixture(t, h)
	tmux := newFakeTmux(t)
	tmux.fail(t, "slow-new", true)
	s, err := h.NewThreadLaterWith("Fix login", "make it faster", startImage)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the start to reach the agent", func() bool { row, _ := h.Thread(s.ID); return row.Detail == "Starting Claude" })
	h.BeginQuit()
	h.App.Stop()
	tmux.fail(t, "slow-new", false)

	second := h.Restart(t)
	row, ok := second.Thread(s.ID)
	if !ok || row.Start != threads.StartFailed || row.FirstMessage != "make it faster" || len(row.FirstFiles) != 1 || row.FirstFiles[0] != s.FirstFiles[0] {
		t.Fatalf("the row after the restart = %+v, %v; want the message and the image", row, ok)
	}
	if err := second.RetryThreadStart(s.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the image", func() bool { return len(imageLines(t, second, s.ID)) >= 1 })
	time.Sleep(300 * time.Millisecond)
	if lines := imageLines(t, second, s.ID); len(lines) != 1 || !strings.Contains(lines[0], "make it faster") {
		t.Errorf("messages with an image = %v, want the first message once", lines)
	}
}
