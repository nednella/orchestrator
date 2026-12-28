package agy

import (
	"reflect"
	"strings"
	"testing"

	"github.com/nednella/orchestrator/internal/agent"
)

// recordedLimits is what the real agy 1.6.4 answered to `agy usage --json`, with its long texts cut.
const recordedLimits = `{"conversation_id":"","status":"SUCCESS","response":"Gemini Models\tWeekly Limit Remaining\t95%\t2027-01-04T03:32:33Z\n","duration_seconds":0,"num_turns":0,"usage":{"input_tokens":0,"output_tokens":0,"thinking_tokens":0,"cache_read_tokens":0,"total_tokens":0},"command":{"name":"usage","data":{"description":"Within each group, models share a weekly limit and a 5-hour limit.","groups":[{"name":"Gemini Models","description":"Models within this group: Gemini Neon","buckets":[{"id":"gemini-weekly","name":"Weekly Limit Remaining","description":"You have used some of your weekly limit, it will fully refresh in 6 days, 20 hours.","window":"weekly","remaining_fraction":0.9479442238807678,"reset_time":"2027-01-04T03:32:33Z"},{"id":"gemini-5h","name":"Five Hour Limit Remaining","window":"5h","remaining_fraction":0.7957034111022949,"reset_time":"2026-12-28T08:32:33Z"}]},{"name":"Claude and GPT models","description":"Models within this group: Claude Opus 5.5","buckets":[{"id":"3p-weekly","name":"Weekly Limit Remaining","window":"weekly","remaining_fraction":1},{"id":"3p-5h","name":"Five Hour Limit Remaining","window":"5h","remaining_fraction":1}]}]}}}`

func TestLimits(t *testing.T) {
	recorded := []agent.Window{
		{Group: "Gemini models", Name: "seven_day", Label: "Weekly", Left: 94.79, ResetsAt: 1799033553000},
		{Group: "Gemini models", Name: "five_hour", Label: "Session", Left: 79.57, ResetsAt: 1798446753000},
		{Group: "Other models", Name: "seven_day", Label: "Weekly", Left: 100},
		{Group: "Other models", Name: "five_hour", Label: "Session", Left: 100},
	}
	for _, tt := range []struct {
		name, script string
		want         []agent.Window
		err          string
	}{
		{"the recorded answer", "cat <<'END'\n" + recordedLimits + "\nEND", recorded, ""},
		{"a group and a limit it does not know", `echo '{"command":{"data":{"groups":[{"name":"New models","buckets":[{"id":"new-daily","name":"Daily limit","window":"daily","remaining_fraction":0},{"id":"new-weekly","window":"weekly"}]}]}}}'`,
			[]agent.Window{{Group: "New models", Name: "new-daily", Label: "Daily limit"}}, ""},
		{"more limits of a group than the known ones", `echo '{"command":{"data":{"groups":[{"name":"Gemini Models","buckets":[{"id":"gemini-weekly","window":"weekly","remaining_fraction":1},{"id":"gemini-image-weekly","name":"Images","window":"weekly","remaining_fraction":0.5},{"id":"gemini-video-weekly","window":"weekly","remaining_fraction":0.25},{"id":"gemini-live","remaining_fraction":0}]}]}}}'`,
			[]agent.Window{
				{Group: "Gemini models", Name: "seven_day", Label: "Weekly", Left: 100},
				{Group: "Gemini Models", Name: "gemini-image-weekly", Label: "Images", Left: 50},
				{Group: "Gemini Models", Name: "gemini-video-weekly", Label: "gemini-video-weekly", Left: 25},
				{Group: "Gemini Models", Name: "gemini-live", Label: "gemini-live"},
			}, ""},
		{"times it cannot read", `echo '{"command":{"data":{"groups":[{"buckets":[{"id":"gemini-5h","remaining_fraction":1,"reset_time":"soon"},{"id":"3p-5h","remaining_fraction":1,"reset_time":7}]}]}}}'`,
			[]agent.Window{{Group: "Gemini models", Name: "five_hour", Label: "Session", Left: 100}, {Group: "Other models", Name: "five_hour", Label: "Session", Left: 100}}, ""},
		{"nothing said of what is left", `echo '{"command":{"data":{"groups":[{"name":"Gemini Models","buckets":[{"id":"gemini-5h","window":"5h"}]}]}}}'`, nil, ""},
		{"no limits", `echo '{"status":"SUCCESS","command":{"data":{"groups":[]}}}'`, nil, "agy usage tells no limits"},
		{"no JSON", "echo Gemini", nil, "read agy's usage answer"},
		{"a failure", "echo 'Fetching usage...' >&2; echo 'not eligible' >&2; exit 1", nil, "agy usage: exit status 1: not eligible"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p, _ := lister(t, `[ "$*" = "usage --json" ] || exit 9`+"\n"+tt.script)
			got, err := p.Limits(t.Context(), "")
			if !reflect.DeepEqual(got, tt.want) || (err == nil) != (tt.err == "") || err != nil && !strings.Contains(err.Error(), tt.err) {
				t.Errorf("Limits = %+v, %v; want %+v, %q", got, err, tt.want, tt.err)
			}
		})
	}
}
