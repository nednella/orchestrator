package agent

import "encoding/json"

// Window is one limit of an agent's plan. Group is the models it is for, as the owner sees them called, "" when it is for
// all of the plan's. Name is five_hour, seven_day, model:<name> or spend, Label what the owner sees it called, Left the
// percent of it left, from 0 to 100, and ResetsAt when it starts again, in unix milliseconds, 0 when the agent does not
// say.
type Window struct {
	Group    string  `json:"group"`
	Name     string  `json:"name"`
	Label    string  `json:"label"`
	Left     float64 `json:"left"`
	ResetsAt int64   `json:"resetsAt"`
}

// The windows most plans have, and their labels.
const (
	FiveHour, FiveHourLabel = "five_hour", "Session"
	SevenDay, SevenDayLabel = "seven_day", "Weekly"
)

// LimitsTeller is a Provider whose running threads tell the limits of its plan, so that Provider.Limits is needed only
// while none runs.
type LimitsTeller interface {
	// ReadUsage reads the windows in an answer of Connection.Usage.
	ReadUsage(answer json.RawMessage) ([]Window, error)
	// ReadRateLimit reads the windows a rate_limit event names.
	ReadRateLimit(info json.RawMessage) []Window
}
