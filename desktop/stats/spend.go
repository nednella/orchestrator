package stats

import (
	"cmp"
	"maps"
	"slices"
	"strconv"

	"github.com/nednella/orchestrator/internal/activity"
	"github.com/nednella/orchestrator/internal/usage"
)

// spend is what API calls used and cost, and which threads made them.
type spend struct {
	usage.Tokens
	threads map[string]bool
}

func (s *spend) count(id string, t usage.Tokens) {
	s.Add(t)
	if s.threads == nil {
		s.threads = map[string]bool{}
	}
	s.threads[id] = true
}

func (s *spend) merge(o spend) {
	s.Add(o.Tokens)
	if s.threads == nil {
		s.threads = map[string]bool{}
	}
	maps.Copy(s.threads, o.threads)
}

func (s spend) row(model, effort string) UsageRow {
	return UsageRow{
		Model: model, Effort: effort, Threads: len(s.threads), Tokens: s.Total(), Cost: s.Dollars(),
		Input: s.Input, Output: s.Output, CacheRead: s.CacheRead, CacheWrite: s.CacheWrite, Thinking: s.Thinking, Unpriced: s.Unpriced,
	}
}

// work is what one issue's threads used, or one thread with no issue.
type work struct {
	issue  int
	thread string // "" for an issue
	title  string // of the latest thread
	lastAt int64
	spend
}

func (w *work) merge(o work) {
	w.issue, w.thread = o.issue, o.thread
	if o.lastAt >= w.lastAt {
		w.lastAt, w.title = o.lastAt, o.title
	}
	w.spend.merge(o.spend)
}

type modelEffort struct{ model, effort string }

// spending is the usage of a day or of a range of days, in all and split up.
type spending struct {
	all     spend
	byModel map[modelEffort]*spend
	byWork  map[string]*work // by "#<issue>" or thread id
}

func (s *spending) count(e activity.Event) {
	if s.byModel == nil {
		s.byModel, s.byWork = map[modelEffort]*spend{}, map[string]*work{}
	}
	s.all.count(e.Thread, e.Tokens)
	key := modelEffort{e.Model, e.Effort}
	if s.byModel[key] == nil {
		s.byModel[key] = &spend{}
	}
	s.byModel[key].count(e.Thread, e.Tokens)
	one := work{issue: e.Issue, title: e.Title, lastAt: e.At}
	one.count(e.Thread, e.Tokens)
	if e.Issue == 0 {
		one.thread = e.Thread
	}
	s.mergeWork(workKey(e.Issue, e.Thread), one)
}

func workKey(issue int, thread string) string {
	if issue > 0 {
		return "#" + strconv.Itoa(issue)
	}
	return thread
}

func (s *spending) mergeWork(key string, o work) {
	if s.byWork[key] == nil {
		s.byWork[key] = &work{}
	}
	s.byWork[key].merge(o)
}

// merge adds o, never sharing its maps: a day's rollup stays in the cache.
func (s *spending) merge(o spending) {
	if o.byModel == nil {
		return
	}
	if s.byModel == nil {
		s.byModel, s.byWork = map[modelEffort]*spend{}, map[string]*work{}
	}
	s.all.merge(o.all)
	for key, sp := range o.byModel {
		if s.byModel[key] == nil {
			s.byModel[key] = &spend{}
		}
		s.byModel[key].merge(*sp)
	}
	for key, w := range o.byWork {
		s.mergeWork(key, *w)
	}
}

// UsageRow is the tokens a model used at one effort, or all of them in the totals.
type UsageRow struct {
	Model      string  `json:"model"`  // "" in the totals and for tokens whose model the agent did not name
	Effort     string  `json:"effort"` // "" when the thread was started without one
	Threads    int     `json:"threads"`
	Tokens     int64   `json:"tokens"` // input, output and cache reads and writes together
	Input      int64   `json:"input"`
	Output     int64   `json:"output"` // thinking included
	CacheRead  int64   `json:"cacheRead"`
	CacheWrite int64   `json:"cacheWrite"`
	Thinking   int64   `json:"thinking"`
	Cost       float64 `json:"cost"`     // US dollars at list prices
	Unpriced   int64   `json:"unpriced"` // the tokens that have no known price, which Cost leaves out
}

// WorkRow is what one issue's threads used, resumed ones included, or one thread with no issue.
type WorkRow struct {
	Project  string  `json:"project"`
	Issue    int     `json:"issue"`  // 0 for a thread with no issue
	Thread   string  `json:"thread"` // "" for an issue
	Title    string  `json:"title"`
	Threads  int     `json:"threads"`
	Tokens   int64   `json:"tokens"`
	Cost     float64 `json:"cost"`
	Unpriced int64   `json:"unpriced"` // the tokens that have no known price, which Cost leaves out
	LastAt   int64   `json:"lastAt"`   // unix ms of the latest usage
}

// Usage is what the agents used over the ledger's days.
type Usage struct {
	Totals     UsageRow   `json:"totals"`
	ByModel    []UsageRow `json:"byModel"` // costliest first
	PricesAsOf string     `json:"pricesAsOf"`
}

func (s spending) usage() Usage {
	u := Usage{Totals: s.all.row("", ""), ByModel: []UsageRow{}, PricesAsOf: usage.PricesAsOf}
	for key, sp := range s.byModel {
		u.ByModel = append(u.ByModel, sp.row(key.model, key.effort))
	}
	slices.SortFunc(u.ByModel, func(a, b UsageRow) int {
		return cmp.Or(cmp.Compare(b.Cost, a.Cost), cmp.Compare(b.Tokens, a.Tokens), cmp.Compare(a.Model, b.Model), cmp.Compare(a.Effort, b.Effort))
	})
	return u
}

func (s spending) work(project string) []WorkRow {
	out := make([]WorkRow, 0, len(s.byWork))
	for _, w := range s.byWork {
		out = append(out, WorkRow{
			Project: project, Issue: w.issue, Thread: w.thread, Title: w.title,
			Threads: len(w.threads), Tokens: w.Total(), Cost: w.Dollars(), Unpriced: w.Unpriced, LastAt: w.lastAt,
		})
	}
	return out
}
