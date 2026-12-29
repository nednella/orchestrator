package agent

import (
	"bytes"
	"context"
	"io"
	"slices"
	"strings"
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

func TestTheEchoHasNoSecret(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		secret string
		writes []string
		want   string
	}{
		"in one write":          {"s3cret", []string{"a s3cret, s3cret\n"}, "a …, …\n"},
		"over two writes":       {"s3cret", []string{"a s3c", "ret b\n"}, "a … b\n"},
		"over each byte":        {"s3cret", strings.Split("a s3cret b\n", ""), "a … b\n"},
		"after a start of its":  {"aab", []string{"a", "a", "a", "b."}, "a…."},
		"a start that goes on":  {"s3cret", []string{"a s3c", "onds\n"}, "a s3conds\n"},
		"a start that ends all": {"s3cret", []string{"a s3c"}, "a s3c"},
		"none to hide":          {"", []string{"a s3c", "ret\n"}, "a s3cret\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var echo bytes.Buffer
			h := &hider{to: &echo, start: Start{Secret: tt.secret}}
			for _, text := range tt.writes {
				if n, err := h.Write([]byte(text)); n != len(text) || err != nil {
					t.Errorf("Write = %d, %v", n, err)
				}
			}
			h.end()
			if echo.String() != tt.want {
				t.Errorf("the echo is %q, want %q", &echo, tt.want)
			}
		})
	}
}

func TestAProcessKeepsTheSecretOutOfItsStderr(t *testing.T) {
	t.Parallel()
	var echo bytes.Buffer
	p, err := StartProcess(context.Background(), Start{Argv: []string{"/bin/sh", "-c", "printf 'env s3c' >&2; sleep 0.1; printf 'ret, s3c' >&2"}, Echo: &echo, Secret: "s3cret"})
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, p.Stdout)
	if err := p.Wait(); err != nil {
		t.Fatal(err)
	}
	if want := "env …, s3c"; echo.String() != want || p.Stderr() != want {
		t.Errorf("the echo is %q and stderr %q, want %q", &echo, p.Stderr(), want)
	}
}
