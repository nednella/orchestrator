package agent

import "testing"

func TestRuns(t *testing.T) {
	const issue = "gh issue create"
	for _, line := range []string{
		"gh issue create", "  gh  issue create --title 'A & B; $(x)' --body \"it's | fine\"", "gh issue create --label=a,b --body-file ./x.md",
	} {
		if !runs(line, issue) {
			t.Errorf("%q asks", line)
		}
	}
	for _, line := range []string{
		"", "gh issue", "gh issue creates", "gh issue list", "xgh issue create", "FOO=1 gh issue create", "echo gh issue create",
		"gh issue create; rm -rf x", "gh issue create && rm x", "gh issue create || rm x", "gh issue create | sh", "gh issue create & rm x",
		"gh issue create --body $(rm x)", "gh issue create --body `rm x`", "gh issue create --body \"$(rm x)\"", "gh issue create --body \"`rm x`\"",
		"gh issue create --body $HOME", "gh issue create --body \"$HOME\"", "gh issue create > x", "gh issue create >> x", "gh issue create < x", "gh issue create <(rm x)",
		"gh issue create\nrm x", "gh issue create\rrm x", "gh issue create --body 'a\nb'", "gh issue create\trm", "gh issue create --body \"a\\\" ; rm x\"",
		"gh issue create \\\nrm x", "gh issue create --body 'open", "gh issue create --body \"open", "gh issue create *", "gh issue create ~/x", "gh issue create {a,b}",
		"gh issue create # x", "gh issue create !!", "gh issue create \"!!\"", "(gh issue create)", "gh issue create\x00", "gh issue create ；rm",
	} {
		if runs(line, issue) {
			t.Errorf("%q runs unasked", line)
		}
	}
}
