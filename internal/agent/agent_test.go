package agent

import "testing"

func TestCheckModel(t *testing.T) {
	t.Parallel()
	low, medium, high := Effort{ID: "low"}, Effort{ID: "medium"}, Effort{ID: "high"}
	known := []Model{{ID: "a", Efforts: []Effort{low, high}}, {ID: "b", Efforts: []Effort{low, medium, high}}}
	tests := []struct {
		name          string
		models        []Model
		model, effort string
		err           string
	}{
		{"an effort the model takes", known, "b", "medium", ""},
		{"an effort the model does not take", known, "a", "medium", `Other takes an effort of low, high, not "medium"`},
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
