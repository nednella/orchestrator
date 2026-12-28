package agent

import (
	"slices"
	"testing"
)

func TestWithoutFlagDropsItsValue(t *testing.T) {
	t.Parallel()
	argv := []string{"agent", "-p", "--display", "summarized", "--last"}
	if got := WithoutFlag(argv, "--display"); !slices.Equal(got, []string{"agent", "-p", "--last"}) {
		t.Errorf("WithoutFlag = %q", got)
	}
	if got := WithoutFlag([]string{"agent", "-p"}, "--display"); !slices.Equal(got, []string{"agent", "-p"}) {
		t.Errorf("without the flag, argv = %q", got)
	}
}
