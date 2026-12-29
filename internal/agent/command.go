package agent

import (
	"slices"
	"strings"
)

// ThreadCommands are the commands every thread may run without asking, at every access: the ones that file an issue for
// the owner's queue or plan one in it.
var ThreadCommands = []string{"gh issue create", "gh issue comment", "gh issue edit"}

// BrowserCommand drives the thread's browser tab. A thread with a browser may run it without asking.
const BrowserCommand = "agent-browser"

// RunsUnasked reports whether the command line is one that a thread started with l may run without asking.
func (l Launch) RunsUnasked(line string) bool {
	return l.Browser && runs(line, BrowserCommand) ||
		slices.ContainsFunc(ThreadCommands, func(command string) bool { return runs(line, command) })
}

// words splits a command line that is one plain command into its words. It reports false for any other: one with a
// shell operator, a substitution, a variable, a pattern, a redirection, an escape or more than one line.
func words(line string) ([]string, bool) {
	var all []string
	var word strings.Builder
	inWord := false
	var quote rune
	for _, r := range line {
		switch {
		case r < ' ' || r == 0x7f:
			return nil, false
		case quote != 0:
			if r == quote {
				quote = 0
				continue
			}
			if quote == '"' && strings.ContainsRune("$`\\!", r) {
				return nil, false
			}
			word.WriteRune(r)
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == ' ':
			if inWord {
				all = append(all, word.String())
				word.Reset()
				inWord = false
			}
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', strings.ContainsRune("_@%+=:,./-", r):
			word.WriteRune(r)
			inWord = true
		default:
			return nil, false
		}
	}
	if quote != 0 {
		return nil, false
	}
	if inWord {
		all = append(all, word.String())
	}
	return all, true
}

// runs reports whether line runs command, as gh issue create, and nothing else.
func runs(line, command string) bool {
	got, plain := words(line)
	want := strings.Fields(command)
	if !plain || len(got) < len(want) {
		return false
	}
	for i, w := range want {
		if got[i] != w {
			return false
		}
	}
	return true
}
