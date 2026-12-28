package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nednella/orchestrator/internal/thread"
)

func TestReadLaunch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "launch.json")
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"model":"agy/gemini-4-neon","effort":"high","access":"supervised","prompt":"Be brief.","mcpConfig":"/m.json","browser":true}`)
	want := Launch{Model: "agy/gemini-4-neon", Effort: "high", Access: thread.Supervised, Prompt: "Be brief.", MCPConfig: "/m.json", Browser: true}
	if got, err := ReadLaunch(path); err != nil || got != want {
		t.Errorf("ReadLaunch = %+v, %v", got, err)
	}
	write(`{"acess":"full"}`)
	if _, err := ReadLaunch(path); err == nil || !strings.Contains(err.Error(), "acess") {
		t.Errorf("a field it does not know: %v", err)
	}
	if _, err := ReadLaunch(path + "x"); err == nil {
		t.Error("no file is no error")
	}
}

func TestCheckModel(t *testing.T) {
	t.Parallel()
	low, medium, high := Effort{ID: "low"}, Effort{ID: "medium"}, Effort{ID: "high"}
	known := []Model{{ID: "a", Efforts: []Effort{low, high}}, {ID: "b", Efforts: []Effort{low, medium, high}}, {ID: "none"}}
	tests := []struct {
		name          string
		models        []Model
		model, effort string
		err           string
	}{
		{"an effort the model takes", known, "b", "medium", ""},
		{"an effort the model does not take", known, "a", "medium", `a takes an effort of low, high, not "medium"`},
		{"an effort for a model that has none", known, "none", "low", `none has no levels of effort, so it does not take "low"`},
		{"an effort no model takes, weakest first", known, "", "max", `Other takes an effort of low, medium, high, not "max"`},
		{"a model that is not in the list", known, "c", "", `Other has no model "c"`},
		{"any model and effort while the list is not known", nil, "other/c", "max", ""},
		{"an effort alone while the list is not known", nil, "", "max", ""},
		{"a flag as the model while the list is not known", nil, "--c", "", `model "--c" is not a model name`},
		{"a flag as the effort while the list is not known", nil, "other/c", "--max", `effort "--max" is not an effort name`},
	}
	for _, tt := range tests {
		msg := ""
		if err := CheckModel("Other", tt.models, tt.model, tt.effort); err != nil {
			msg = err.Error()
		}
		if msg != tt.err {
			t.Errorf("%s: CheckModel = %q, want %q", tt.name, msg, tt.err)
		}
	}
}
