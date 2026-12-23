package github

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/nednella/orchestrator/internal/atomicfile"
	"github.com/nednella/orchestrator/internal/environ"
	"github.com/nednella/orchestrator/internal/util"
)

const (
	gitConfigFile = "gitconfig"
	shellFile     = "shell"
)

// files are a caller's files: gh's config folder, which sends gh to the app's socket with the pass as its login, the
// settings for git, and the script for the agent's shell. The app writes them again at each start, so a thread that
// outlived the app reaches the new one.
func (g *Gateway) files(pass string, owners []string) map[string]string {
	return map[string]string{
		"config.yml":  "version: \"1\"\nhttp_unix_socket: " + strconv.Quote(g.socket) + "\n",
		"hosts.yml":   "github.com:\n    oauth_token: " + pass + "\n    user: orchestrator\n    git_protocol: https\n",
		gitConfigFile: g.gitConfig(pass, owners),
		shellFile:     g.shellScript(),
	}
}

// ghEnv sends gh to the app. The empty variables hide a token that a tmux server started by an older app may hold.
func ghEnv(dir string) []string {
	return []string{"GH_CONFIG_DIR=" + dir, "GH_TOKEN=", "GITHUB_TOKEN=", "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "GH_TELEMETRY=false"}
}

// gitEnv adds the gitconfig in dir, and the rules for owners, to what git reads in the environment already.
func (g *Gateway) gitEnv(dir string, owners ...string) []string {
	n, _ := strconv.Atoi(environ.Get(g.env, "GIT_CONFIG_COUNT"))
	var env []string
	add := func(key, value string) {
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", n, key), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", n, value))
		n++
	}
	add("include.path", filepath.Join(dir, gitConfigFile))
	for _, owner := range owners {
		for _, address := range githubAddresses {
			add("url."+g.gitBase()+owner+"/.insteadOf", address+owner+"/")
		}
	}
	return append(env, "GIT_CONFIG_COUNT="+strconv.Itoa(n), "GIT_TERMINAL_PROMPT=0")
}

func (g *Gateway) gitBase() string { return "http://" + g.gitHere() + "/" }

func (g *Gateway) gitHere() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.gitAddr
}

// githubAddresses are how an address of a repository on GitHub starts.
var githubAddresses = []string{"https://github.com/", "git@github.com:", "ssh://git@github.com/"}

// gitConfig sends git to the app for every address of github.com, with the pass in a header, so it is in no address git
// prints. git takes the longest insteadOf that matches, and the first of two as long. So a rule for git@github.com: in
// the owner's own config wins over the general one here, and each of owners, whose repositories the caller may work in,
// has a longer one.
func (g *Gateway) gitConfig(pass string, owners []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "[http %q]\n\textraHeader = \"Authorization: Bearer %s\"\n\tproxy = \"\"\n", g.gitBase(), pass)
	b.WriteString("[credential \"https://github.com\"]\n\thelper = \"\"\n")
	rules := func(prefix string) {
		fmt.Fprintf(&b, "[url %q]\n", g.gitBase()+prefix)
		for _, address := range githubAddresses {
			fmt.Fprintf(&b, "\tinsteadOf = %q\n", address+prefix)
		}
	}
	rules("")
	for _, owner := range owners {
		rules(owner + "/")
	}
	return b.String()
}

var remoteOwner = regexp.MustCompile(`github\.com[:/]([\w-]+)/`)

// ownersOf are the owners of the GitHub repositories that the remotes of the repositories at dirs name.
func (g *Gateway) ownersOf(ctx context.Context, dirs ...string) []string {
	var owners []string
	for _, dir := range dirs {
		remotes, err := g.run(ctx, dir, "git", "config", "--get-regexp", `^remote\..*\.(push)?url$`)
		if err != nil {
			continue // no repository, or one with no remote
		}
		for _, m := range remoteOwner.FindAllStringSubmatch(string(remotes), -1) {
			if !slices.Contains(owners, m[1]) {
				owners = append(owners, m[1])
			}
		}
	}
	return owners
}

// shellScript takes away a gh function or alias of the owner's shell, which would win over PATH and ask 1Password for a
// token of its own. A script the owner's own environment names still runs.
func (g *Gateway) shellScript() string {
	script := "unset -f gh 2>/dev/null\nunalias gh 2>/dev/null\n"
	if own := environ.Get(g.env, "CLAUDE_ENV_FILE"); own != "" {
		script += "[ -r " + util.ShellQuote(own) + " ] && . " + util.ShellQuote(own) + "\n"
	}
	return script + "true\n"
}

// writeCommand writes the gh the threads run, which runs the real one. gh finds its repository by the addresses git
// shows for the remotes, so it must not see the rules that send git to the app.
func (g *Gateway) writeCommand() error {
	gh, err := environ.LookPath(g.env, "gh")
	if err != nil {
		return nil // no gh to run, as the thread's shell then says
	}
	script := "#!/bin/sh\nunset GIT_CONFIG_COUNT\n" +
		"if [ ! -S " + util.ShellQuote(g.socket) + " ]; then\n" +
		"\techo 'orchestrator is closed, so gh cannot reach GitHub: open the app and try again' >&2\n\texit 1\nfi\n" +
		"exec " + util.ShellQuote(gh) + " \"$@\"\n"
	return atomicfile.Write(filepath.Join(g.dir, "bin", "gh"), []byte(script), 0o700)
}
