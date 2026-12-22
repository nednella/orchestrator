package github

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestGraphQLRefusesTheOwnersActions(t *testing.T) {
	for _, field := range ownersMutations {
		for form, doc := range map[string]string{
			"plain":              `mutation { ` + field + `(input: {pullRequestId: "PR_1"}) { clientMutationId } }`,
			"named":              `mutation M($input: X!) { ` + field + `(input: $input) { clientMutationId } }`,
			"alias":              `mutation { addComment: ` + field + `(input: {}) { clientMutationId } }`,
			"second field":       `mutation { addComment(input: {body: "}"}) { clientMutationId } ` + field + `(input: {}) { clientMutationId } }`,
			"second operation":   `query Q { viewer { login } } mutation M { ` + field + `(input: {}) { clientMutationId } }`,
			"behind a comment":   "# }\nmutation { # {\r" + field + `(input: {}) { clientMutationId } }`,
			"after a string":     `mutation { addComment(input: {body: "\\"}) { clientMutationId } ` + field + `(input: {}) { clientMutationId } }`,
			"after a block":      `mutation { addComment(input: {body: """ \""" " { """}) { clientMutationId } ` + field + `(input: {}) { clientMutationId } }`,
			"with a directive":   `mutation @a(b: "{") { ` + field + ` @include(if: true) (input: {}) { clientMutationId } }`,
			"no space, commas":   `mutation{,` + field + `(input:{}){clientMutationId}}`,
			"default of a value": `mutation M($a: T = {b: "{"}) { ` + field + `(input: $a) { clientMutationId } }`,
		} {
			if err := checkGraphQL(doc, true); err == nil {
				t.Errorf("%s, %s: allowed", field, form)
			} else if form == "plain" && !errors.Is(err, errOwners) {
				t.Errorf("%s: %v, want the owner's reason", field, err)
			}
			if checkGraphQL(doc, false) == nil {
				t.Errorf("%s, %s: a Read thread may", field, form)
			}
		}
	}
	for _, field := range ownersMutations {
		if slices.Contains(writeMutations, field) {
			t.Errorf("%s is on the list of writes", field)
		}
	}
}

func TestGraphQLRefusesWhatItCannotRead(t *testing.T) {
	for _, doc := range []string{
		`mutation { ...F } fragment F on Mutation { addComment(input: {}) { clientMutationId } }`,
		`mutation { ... on Mutation { addComment(input: {}) { clientMutationId } } }`,
		`mutation { addComment(input: {body: "a` + "\n" + `"}) { clientMutationId } }`,
		`mutation { addComment(input: {body: "a\` + "\n" + `"}) { clientMutationId } }`,
		`mutation { addComment(input: {body: """a}) { clientMutationId } }`,
		`mutation { addComment(input: (]) { clientMutationId } }`,
		`mutation { addComment`,
		`mutation`,
		`subscription { a }`,
		`{ viewer { login } } }`,
		"\ufeffmutation { addComment(input: {}) { clientMutationId } }",
		"mutation\u00a0{ addComment(input: {}) { clientMutationId } }",
	} {
		if checkGraphQL(doc, true) == nil {
			t.Errorf("allowed: %s", doc)
		}
	}
}

func TestGraphQLAllows(t *testing.T) {
	read := []string{
		`{ viewer { login } }`,
		`query Q($owner: String!, $n: Int = -1) @d { repository(owner: $owner) { pullRequests(first: $n) { ...F } } } fragment F on PullRequest @d { number }`,
		`query { search(query: "mutation { deleteRepository }") { a } } # mutation { deleteRepository }`,
		``,
	}
	for _, field := range readMutations {
		read = append(read, `mutation M($input: I!) { `+field+`(input: $input) { clientMutationId } }`)
	}
	for _, doc := range read {
		if err := checkGraphQL(doc, false); err != nil {
			t.Errorf("Read, %s: %v", doc, err)
		}
	}
	for _, field := range writeMutations {
		doc := `mutation { ` + field + `(input: {}) { clientMutationId } }`
		if err := checkGraphQL(doc, true); err != nil {
			t.Errorf("Write, %s: %v", field, err)
		}
		if !slices.Contains(readMutations, field) && !errors.Is(checkGraphQL(doc, false), errRead) {
			t.Errorf("%s: a Read thread may", field)
		}
	}
	if err := checkGraphQL(`mutation { deleteRepository(input: {}) { clientMutationId } }`, true); err == nil || !strings.Contains(err.Error(), "deleteRepository") {
		t.Errorf("a mutation on no list: %v", err)
	}
}

func TestREST(t *testing.T) {
	const repo = "/repos/acme/widgets/"
	for _, c := range []struct {
		method, path, body string
		want               error // nil for allowed, errOwners, or errAny for any refusal
	}{
		{"PUT", repo + "pulls/5/merge", "", errOwners},
		{"PUT", repo + "pulls/5/merge/", "", errOwners},
		{"POST", repo + "pulls/5/requested_reviewers", `{"reviewers":["amy"]}`, errOwners},
		{"DELETE", repo + "pulls/5/requested_reviewers", `{"reviewers":["amy"]}`, errOwners},
		{"POST", repo + "merges", `{"base":"main","head":"x"}`, errOwners},
		{"PUT", "/repositories/12/pulls/5/merge", "", errOwners},
		{"PATCH", repo + "pulls/5", `{"draft":false}`, errAny},
		{"PATCH", repo + "pulls/5", `{"title":"a","reviewers":["amy"]}`, errAny},
		{"PATCH", repo + "pulls/5", `[]`, errAny},
		{"PUT", repo + "pulls/5/%6derge", "", errAny},
		{"PUT", repo + "issues/5/labels/../../../pulls/5/merge", "", errAny},
		{"DELETE", repo + "issues/5/labels/a%2f..%2fb", "", errAny},
		{"PUT", repo + "/pulls/5/x", "", errAny},
		{"DELETE", "/repos/acme/widgets", "", errAny},
		{"PATCH", "/repos/acme/widgets", `{"private":false}`, errAny},
		{"POST", repo + "hooks", "{}", errAny},
		{"POST", repo + "dispatches", "{}", errAny},
		{"PUT", repo + "contents/a.txt", "{}", errAny},
		{"PATCH", repo + "git/refs/heads/main", "{}", errAny},
		{"POST", "/user/keys", "{}", errAny},

		{"PATCH", repo + "pulls/5", `{"title":"a","body":"b"}`, nil},
		{"POST", repo + "issues", `{"title":"a"}`, nil},
		{"PATCH", repo + "issues/5", `{"title":"a"}`, nil},
		{"POST", repo + "issues/5/comments", `{"body":"a"}`, nil},
		{"POST", repo + "issues/5/labels", `{"labels":["a"]}`, nil},
		{"DELETE", repo + "issues/5/labels/needs%20plan", "", nil},
		{"POST", repo + "pulls/5/comments/9/replies", `{"body":"a"}`, nil},
		{"POST", repo + "pulls/5/reviews", `{"event":"COMMENT"}`, nil},
		{"POST", repo + "labels", `{"name":"a"}`, nil},
		{"POST", repo + "actions/runs/77/rerun-failed-jobs", "", nil},
		{"DELETE", repo + "git/refs/heads/fix/a", "", nil},
		{"POST", "/user/repos", `{"name":"a"}`, nil},
	} {
		_, err := checkREST(restWrites, c.method, c.path, []byte(c.body), true)
		if (err == nil) != (c.want == nil) || c.want == errOwners && !errors.Is(err, errOwners) {
			t.Errorf("%s %s %s: %v", c.method, c.path, c.body, err)
		}
		if _, err := checkREST(restWrites, c.method, c.path, []byte(c.body), false); err == nil {
			t.Errorf("%s %s: a Read thread may", c.method, c.path)
		}
	}
}

var errAny = errors.New("any refusal")
