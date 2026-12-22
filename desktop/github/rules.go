package github

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// The rules are allow lists: a write that is on none of them is refused, so what GitHub adds later is refused until it
// is listed here. A thread may read everything the token may.

var (
	errOwners = errors.New("orchestrator refuses this: merging a pull request, marking it ready and requesting reviewers are the owner's alone. Tell the owner it is ready for them")
	errRead   = errors.New("orchestrator refuses this: a thread with Read access only reads from GitHub, but for filing, commenting on and labelling issues with gh issue")
)

func errNotListed(what string) error {
	return fmt.Errorf("orchestrator refuses this: %s is not among the writes a thread may make on GitHub", what)
}

// readMutations are what a Read thread may write, as internal/prompts/read.md tells it to: gh issue create, gh issue
// comment, and gh issue edit with --add-label and --remove-label.
var readMutations = []string{"createIssue", "addComment", "addLabelsToLabelable", "removeLabelsFromLabelable"}

var writeMutations = append([]string{
	// issues
	"updateIssue", "closeIssue", "reopenIssue", "deleteIssue", "transferIssue", "pinIssue", "unpinIssue",
	"updateIssueIssueType", "addSubIssue", "removeSubIssue", "reprioritizeSubIssue", "addBlockedBy", "removeBlockedBy",
	"addProjectV2ItemById", "deleteProjectV2Item",
	// issues and pull requests
	"replaceActorsForAssignable", "addAssigneesToAssignable", "removeAssigneesFromAssignable", "lockLockable", "unlockLockable",
	"updateIssueComment", "deleteIssueComment", "minimizeComment", "unminimizeComment", "addReaction", "removeReaction",
	"createLabel", "updateLabel", "deleteLabel",
	// pull requests
	"createPullRequest", "updatePullRequest", "closePullRequest", "reopenPullRequest", "revertPullRequest", "updatePullRequestBranch",
	"addPullRequestReview", "submitPullRequestReview", "addPullRequestReviewComment", "addPullRequestReviewThread",
	"addPullRequestReviewThreadReply", "updatePullRequestReviewComment", "deletePullRequestReviewComment",
	"resolveReviewThread", "unresolveReviewThread",
	// repositories
	"createRepository", "cloneTemplateRepository",
}, readMutations...)

// ownersMutations are the owner's alone. They are on no list, and are named only to say why they are refused.
var ownersMutations = []string{
	"mergePullRequest", "enablePullRequestAutoMerge", "disablePullRequestAutoMerge", "enqueuePullRequest", "dequeuePullRequest", "mergeBranch",
	"markPullRequestReadyForReview", "convertPullRequestToDraft", "requestReviews", "requestReviewsByLogin",
}

// checkGraphQL refuses a document with a mutation the caller may not run.
func checkGraphQL(doc string, write bool) error {
	fields, err := mutationsOf(doc)
	if err != nil {
		return err
	}
	for _, field := range fields {
		switch {
		case slices.Contains(ownersMutations, field):
			return errOwners
		case write && slices.Contains(writeMutations, field), slices.Contains(readMutations, field):
		case write:
			return errNotListed("the mutation " + field)
		default:
			return errRead
		}
	}
	return nil
}

type restRule struct {
	methods string
	path    *regexp.Regexp
	fields  []string // the only fields the body may set; nil for any
}

func rest(methods, path string, fields ...string) restRule {
	return restRule{methods, regexp.MustCompile(`^/(?:repos/[\w.-]+/[\w.-]+|repositories/\d+)/` + path + `$`), fields}
}

var restWrites = []restRule{
	rest("POST", `issues`),
	rest("PATCH", `issues/\d+`),
	rest("POST", `issues/\d+/(?:comments|labels|assignees|reactions|sub_issues)`),
	rest("PUT DELETE", `issues/\d+/labels`),
	rest("DELETE", `issues/\d+/(?:labels/[^/]+|assignees|reactions/\d+|sub_issue)`),
	rest("PATCH DELETE", `(?:issues|pulls)/comments/\d+`),
	rest("POST", `(?:issues|pulls)/comments/\d+/reactions`),
	rest("DELETE", `(?:issues|pulls)/comments/\d+/reactions/\d+`),
	rest("PATCH", `pulls/\d+`, "title", "body", "base", "state", "maintainer_can_modify"),
	rest("POST", `pulls/\d+/(?:comments|comments/\d+/replies|reviews|reviews/\d+/events)`),
	rest("PUT", `pulls/\d+/reviews/\d+`),
	rest("POST", `labels`),
	rest("PATCH DELETE", `labels/[^/]+`),
	rest("POST", `actions/runs/\d+/(?:rerun|rerun-failed-jobs|cancel|force-cancel)`),
	rest("POST", `actions/jobs/\d+/rerun`),
	rest("DELETE", `actions/runs/\d+`),
	rest("POST", `actions/workflows/[\w.-]+/dispatches`),
	rest("PUT", `actions/workflows/[\w.-]+/(?:enable|disable)`),
	rest("POST", `releases(?:/generate-notes)?`),
	rest("PATCH DELETE", `releases/(?:assets/)?\d+`),
	// gh pr close --delete-branch and gh release delete --cleanup-tag
	rest("DELETE", `git/refs/(?:heads|tags)/[\w./-]+`),
	{methods: "POST", path: regexp.MustCompile(`^/(?:user|orgs/[\w-]+)/repos$`)},
}

// uploads are the writes at uploads.github.com: a release's assets, and the pictures of gh issue create --attach.
var uploads = []restRule{
	rest("POST", `releases/\d+/assets`),
	{methods: "POST", path: regexp.MustCompile(`^/user-attachments/assets$`)},
}

var ownersPaths = regexp.MustCompile(`/pulls/\d+/(?:merge|requested_reviewers)$|/merges$`)

// oddPath is what could make GitHub read a path otherwise than the rules do.
var oddPath = regexp.MustCompile(`(?i)\.\.|//|\\|%2f|%2e|%5c|%25|;`)

// checkREST refuses a write the caller may not make, and returns the body to send: the one it checked, where it had to
// read the fields. path is the escaped path.
func checkREST(rules []restRule, method, path string, body []byte, write bool) ([]byte, error) {
	if ownersPaths.MatchString(strings.TrimRight(path, "/")) {
		return nil, errOwners
	}
	if !write {
		return nil, errRead
	}
	if !oddPath.MatchString(path) {
		for _, rule := range rules {
			if !slices.Contains(strings.Fields(rule.methods), method) || !rule.path.MatchString(path) {
				continue
			}
			if rule.fields == nil {
				return body, nil
			}
			return onlyFields(body, rule.fields)
		}
	}
	return nil, errNotListed(method + " " + path)
}

// onlyFields is the JSON object in body, written again so GitHub reads what was checked, when it sets nothing but
// fields.
func onlyFields(body []byte, fields []string) ([]byte, error) {
	var set map[string]json.RawMessage
	if err := json.Unmarshal(body, &set); err != nil {
		return nil, errors.New("orchestrator refuses this: the body is not a JSON object")
	}
	for field := range set {
		if !slices.Contains(fields, field) {
			return nil, errNotListed("the field " + field)
		}
	}
	return json.Marshal(set)
}
