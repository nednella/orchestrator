package agent

// Headless is an agent that can answer one prompt with no one at the terminal.
type Headless struct {
	Name string
	// Check exits 0 when the agent is installed and signed in. It must not spend a request.
	Check []string
	// Argv is the command that runs prompt with the web, and nothing else.
	Argv func(prompt string) []string
	// Env keeps what the agent needs to start, find its login and reach its provider.
	Env func(environ []string) []string
}
