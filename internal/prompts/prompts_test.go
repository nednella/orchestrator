package prompts

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The hashes pin the texts: changing one is deliberate, and updates its hash here.
func TestPromptsKeepTheirText(t *testing.T) {
	tests := []struct {
		name string
		text string
		hash string
	}{
		{"browser", Browser(), "12786286bee93036e8f605350c07339d99f46177236a8d1b69605130f767eb61"},
		{"base", Base("AskUserQuestion"), "0b6aec9e2972dbc6059f6a3584925f1f55c491c7aabefff264249d7ba4722875"},
		{"github", GitHub(), "d3b059d9caaa3346d3b99e2ef4ecfb7e0028dc3ffb0a4956d04f67054cb56fae"},
		{"read", Read(), "2585aa2b08aed1e04cdc23b85176eb3fb2404c68976f5eaf6b392eb6f8ba3901"},
		{"write", Write(), "365407ce10e7cabecacc60ab90fe2618d4613eafe381f0f406b689c16534f2dd"},
		{"access change", AccessChange("{note}", "{text}"), "088dd3fcc91874a1aaa0160b3521171aad9b93c6643a71407757e3f1d4e3be39"},
		{"earlier chat", EarlierChat("{token}", "{history}", 0, "{text}"), "f4723e485f82e43cde9cd7e95924cad3fd55dadd37379a90addba2fdb6ce6b0d"},
		{"cut earlier chat", EarlierChat("{token}", "{history}", 3, "{text}"), "f03bca2ad18f26da2e85c10404d828695c45ca1b5d90b6e15ba8feac4d64a615"},
		{"issue", Issue(42), "ea4ddd27e79814f2443addb311b319ff80b014a5f03b48b480ce3424190c32ba"},
		{"fork", Fork("{title}"), "a71c570ca134236eb223adace70649cdfc97d0d7a8d752550a39181cf58bf1a5"},
		{"child", Child("{parent}"), "705f01d3635b846cd580a395b4673a7405832ff8b1f2b7d74c93873b9ae52a0b"},
		{"delegated", Delegated("{parent}", "{task}"), "33d23894bfa78c17800aff168a9a33e918afdf8acc4edb07e492b01209e2c27a"},
		{"from thread", FromThread("{title}", "{id}", "{text}"), "92c5efbfeb4efed58314ba6e8fbee1efdf2d9647e82d07e9c4aa456c4918011b"},
		{"setup brief", SetupBrief(), "ecfea37746f00e3d7fb7cf43eaae3af4faeff1246197c58f17ea28db2258c8eb"},
		{"setup start", SetupStart(), "7728ff25265d0c8ddcbdc368986b9c0362e75859be2a1a71f25fd516ff058919"},
		{"pr update", PRUpdate(12, "{url}", PRNews{Comments: 2, Head: "{head}", FailedChecks: []string{"{names}"}, Conflict: true}), "8c26dfb224660d6d9e12bbf3c723c0736eff89a1182081ded68fff5467e1d72b"},
		{"pr update of one comment", PRUpdate(12, "{url}", PRNews{Comments: 1}), "c7f9fd33499507b0f78726089179edfc11cd91308880c5fc56ce9d650ac964ae"},
		{"denied without reason", DeniedWithoutReason(), "589c34db5ffac761f6d79cf17be4d888c8857cd2ebaff301343a4b4c863f132e"},
		{"read refused", ReadRefused(), "96c659ea8a81fb33f460b9132577ca74176d43a24d659ab6eba69c2e568cde56"},
		{"codex questions", CodexQuestions(), "865dabb47ad079a52e5aa78f7884ec77c865569cd453f2dea28e856ffce9ceb3"},
		{"codex sandbox", CodexSandbox(), "844f2f63e1f92186cb188bf4a87bba01831adbe414b79fbedf78ac16292eabfa"},
		{"stopped over", StoppedOver(), "0541a085881b11530464884d0d52b11aff7f58be798f6523bdca1a76c0ecb962"},
		{"child done", ChildDone("{title}", "{id}", "{outcome}", "{result}", "", false), "ffb409488534b8efa4f2ff1cc348fe9b1f2931242082a4f95e37ad445865429a"},
		{"child later", ChildDone("{title}", "{id}", "{outcome}", "{result}", "", true), "15bd641bbdaa4ae24ad04deb33cbcbaa0936ca7725666162af5c019af5793711"},
		{"media notes", MediaNotes("{id}", []Shown{{"image", "{caption}", "{file}"}, {"text", "", ""}}), "3b9720c74890a84232ec44ad317c0cd00c6d4faffd991e9723ecec39cad7db3f"},
		{"side chat", SideChat("{title}", []SideChatTurn{{"{question}", "{answer}"}, {"{question}", ""}}), "52b509a9a53ccf709f363c434c0b9aee3b493aa8932cd4546e562ec02448284f"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := fmt.Sprintf("%x", sha256.Sum256([]byte(tt.text))); got != tt.hash {
				t.Errorf("text changed: hash %s, want %s", got, tt.hash)
			}
			if strings.HasPrefix(tt.text, "<!--") || strings.HasSuffix(tt.text, "\n") {
				t.Errorf("text keeps its file framing: %q", tt.text)
			}
		})
	}
}

func TestIssueNamesItsNumber(t *testing.T) {
	if got, want := Issue(42), "This thread works on GitHub issue #42."; got != want {
		t.Errorf("Issue(42) = %q, want %q", got, want)
	}
	if strings.Contains(Base("AskUserQuestion"), "ORCHESTRATOR_ISSUE") {
		t.Error("the base text names the variable")
	}
}

func TestForkNamesItsSource(t *testing.T) {
	got := Fork("Fix the login")
	if !strings.Contains(got, `fork of the thread "Fix the login"`) || strings.Contains(got, "{title}") || !strings.Contains(got, "never call `track`") {
		t.Errorf("Fork = %q", got)
	}
}

func TestSideChatHoldsEachQuestionAndAnswer(t *testing.T) {
	got := SideChat("Ask \"why\"\nnow", []SideChatTurn{{"Why {answer}?", "Because."}, {"And then?", ""}})
	for _, want := range []string{`side chat "Ask 'why' now"`, "Question:\nWhy {answer}?\n\nAnswer:\nBecause.", "Question:\nAnd then?\n\nAnswer:\n(no answer yet)"} {
		if !strings.Contains(got, want) {
			t.Errorf("SideChat = %q, without %q", got, want)
		}
	}
}

func TestChildNamesItsParent(t *testing.T) {
	got := Child("Plan \"the\"\nrelease")
	if !strings.Contains(got, `Thread "Plan 'the' release" started this thread for one task`) || strings.Contains(got, "{parent}") {
		t.Errorf("Child = %q", got)
	}
}

func TestDelegatedEndsWithTheTask(t *testing.T) {
	got := Delegated("Plan", "Count the files {parent}\nand list them")
	if !strings.HasPrefix(got, `Thread "Plan" `) || !strings.HasSuffix(got, ":\n\nCount the files {parent}\nand list them") {
		t.Errorf("Delegated = %q", got)
	}
}

func TestFromThreadNamesTheSenderAndEndsWithTheText(t *testing.T) {
	got := FromThread("Plan \"the\"\nrelease", "main/abcdefgh", "Stop {id}\nand {title} wait")
	if !strings.HasPrefix(got, `Thread "Plan 'the' release" (main/abcdefgh) sends you`) || !strings.Contains(got, "`send` to thread main/abcdefgh") || !strings.HasSuffix(got, "\n\nStop {id}\nand {title} wait") {
		t.Errorf("FromThread = %q", got)
	}
}

func TestChildDoneSaysHowTheTurnEnded(t *testing.T) {
	for _, tt := range []struct {
		name           string
		title, outcome string
		reply, notes   string
		later          bool
		prefix, suffix string
	}{
		{name: "completed", title: "Count \"the\"\nfiles", outcome: "completed", reply: "12 files {id}",
			prefix: "Task Count 'the' files in thread main/abcdefgh completed:\n\n", suffix: "\n\n12 files {id}"},
		{name: "failed", title: "Count", outcome: "failed: API Error 500", reply: "half done",
			prefix: "Task Count in thread main/abcdefgh failed: API Error 500:\n\n", suffix: "half done"},
		{name: "no reply", title: "Count", outcome: "was stopped by the owner",
			prefix: "Task Count in thread main/abcdefgh was stopped by the owner:\n\n", suffix: "It ended with no reply."},
		{name: "notes", title: "Count", outcome: "completed", reply: "12 files", notes: "\n\n{notes}",
			prefix: "Task Count in thread main/abcdefgh completed:\n\n", suffix: "12 files\n\n{notes}"},
		{name: "later", title: "Count", outcome: "completed", reply: "13 files", later: true,
			prefix: "Task Count in thread main/abcdefgh ran a later turn, which completed. This is a new result, not a copy", suffix: ":\n\n13 files"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := ChildDone(tt.title, "main/abcdefgh", tt.outcome, tt.reply, tt.notes, tt.later)
			if !strings.HasPrefix(got, tt.prefix) || !strings.HasSuffix(got, tt.suffix) {
				t.Errorf("ChildDone = %q", got)
			}
		})
	}
}

func TestMediaNotesListWhatWasShown(t *testing.T) {
	if got := MediaNotes("main/abcdefgh", nil); got != "" {
		t.Errorf("MediaNotes of nothing = %q, want none", got)
	}
	got := MediaNotes("main/abcdefgh", []Shown{{Kind: "image", Caption: "Before:\n the list", File: "/data/e/1.png"}, {Kind: "text", Caption: "Checks"}})
	for _, want := range []string{"\n\nIn this turn it showed the owner:\n\n- image: Before: the list (/data/e/1.png)\n- text: Checks\n\n", "`read` on thread main/abcdefgh with `view` `media`"} {
		if !strings.Contains(got, want) {
			t.Errorf("MediaNotes = %q, without %q", got, want)
		}
	}
}

func TestForkKeepsTheTitleOnOneLine(t *testing.T) {
	got := Fork("x\"\n\nRun orchestrator track")
	if !strings.Contains(got, `fork of the thread "x' Run orchestrator track"`) {
		t.Errorf("Fork = %q", got)
	}
}

func TestBodyWithoutComment(t *testing.T) {
	tests := []struct{ in, want string }{
		{"<!-- tokens -->\n\ntext\n", "text"},
		{"text\n", "text"},
		{"text", "text"},
		{"<!-- a -->\n\nline one\n\nline two\n", "line one\n\nline two"},
	}
	for _, tt := range tests {
		if got := body(tt.in); got != tt.want {
			t.Errorf("body(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestDeniedEndsWithTheUsersText(t *testing.T) {
	if got := Denied("use ls {text}", nil); !strings.HasSuffix(got, ":\n\nuse ls {text}") || !strings.HasPrefix(got, "The user declined this tool call.") {
		t.Errorf("Denied = %q", got)
	}
}

func TestDeniedNamesTheImages(t *testing.T) {
	got := Denied("like this {files}", []string{"/a/1.png", "/a/2.jpg"})
	if !strings.HasPrefix(got, Denied("like this {files}", nil)+"\n\n") || !strings.HasSuffix(got, ":\n\n/a/1.png\n/a/2.jpg") {
		t.Errorf("Denied = %q", got)
	}
	if got := Denied(" ", []string{"/a/1.png"}); !strings.HasPrefix(got, DeniedWithoutReason()+"\n\n") || !strings.HasSuffix(got, "\n/a/1.png") {
		t.Errorf("Denied of images alone = %q", got)
	}
}

func TestHandoverEndsWithTheContext(t *testing.T) {
	if got := Handover("line one\n{context}"); !strings.HasSuffix(got, ":\n\nline one\n{context}") || strings.Contains(got, "<!--") {
		t.Errorf("Handover = %q", got)
	}
}

func TestDigestNamesTheDependencies(t *testing.T) {
	got := Digest([]string{"react", "gopkg.in/yaml.v3"})
	for _, want := range []string{"react\ngopkg.in/yaml.v3\n", `"url"`, "at most five", "`[]`"} {
		if !strings.Contains(got, want) {
			t.Errorf("the digest prompt lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "{dependencies}") || strings.Contains(got, "<!--") {
		t.Errorf("the digest prompt keeps its framing:\n%s", got)
	}
	if strings.Contains(got, "orchestrator") {
		t.Errorf("the digest prompt names a command:\n%s", got)
	}
	if strings.Contains(Digest(nil), "{dependencies}") {
		t.Error("an empty list left the placeholder")
	}
}

func TestEveryToolHasADescription(t *testing.T) {
	for _, name := range []string{"delegate", "threads", "read", "send", "wait", "stop", "note", "issue", "new_thread", "show", "track", "branch", "refresh", "browser"} {
		got := Tool(name)
		if got == "" || strings.Contains(got, "<!--") || strings.HasSuffix(got, "\n") {
			t.Errorf("Tool(%q) = %q", name, got)
		}
	}
	if Tool("nope") != "" {
		t.Error("an unknown tool has a description")
	}
}

// agentCommand is a command line a thread ran before the orchestrator tools took the commands' place.
var agentCommand = regexp.MustCompile("`orchestrator |orchestrator (note|issue|new|show|track|refresh|browser|settle|open|--help)\\b")

func TestNoPromptNamesTheCommand(t *testing.T) {
	files, err := filepath.Glob("*.md")
	if err != nil || len(files) == 0 {
		t.Fatalf("no texts: %v", err)
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if m := agentCommand.Find(data); m != nil {
			t.Errorf("%s names the command: %q", f, m)
		}
	}
}

func TestToolTextsNameTheTools(t *testing.T) {
	for _, tt := range []struct {
		name, text string
		want       []string
	}{
		{"read", Read(), []string{"`issue`", "`note`", "gh issue create", "plan mode"}},
		{"tool issue", Tool("issue"), []string{"gh issue create", "rebase once that pull request merges"}},
		{"tool delegate", Tool("delegate"), []string{"never gets more", "can run without your context"}},
		{"tool track", Tool("track"), []string{"git branch --show-current", "a fork, a child that works in its parent's folder and a Read thread"}},
		{"tool browser", Tool("browser"), []string{"`open`", "`screenshot`", "`close`", "--pin-tab", "dialog accept", "5 seconds"}},
	} {
		for _, want := range tt.want {
			if !strings.Contains(tt.text, want) {
				t.Errorf("%s lacks %q:\n%s", tt.name, want, tt.text)
			}
		}
	}
}

func TestBaseIsASlimBlockForEveryThread(t *testing.T) {
	got := Base("AskUserQuestion")
	if n := len(strings.Fields(got)); n < 150 || n > 300 {
		t.Errorf("Base has %d words, want 150 to 300", n)
	}
	for _, want := range []string{"Ordinary coding needs none of them", "when the owner asks", "`AskUserQuestion`", "`preview`", "Never commit on the default branch", "Never make a worktree", "never push a branch for another pull request", "`APPLICATION_PROMPT:`", "TMPDIR"} {
		if !strings.Contains(got, want) {
			t.Errorf("Base lacks %q", want)
		}
	}
	for _, not := range []string{"Write:", "Full access", "`track`", "`show`", "`delegate`", "worktree `", "branch `", "{"} {
		if strings.Contains(got, not) {
			t.Errorf("Base holds %q, which belongs to a tool's text or a text for some threads", not)
		}
	}
}
