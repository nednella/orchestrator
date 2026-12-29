package chat

import (
	"encoding/json"
	"testing"
)

func TestTheAnswerToASecretQuestionIsNotKept(t *testing.T) {
	const (
		plain  = `{"questions":[{"question":"Which key?"}]}`
		secret = `{"questions":[{"question":"Which key?","isSecret":true},{"question":"Which host?"}]}`
	)
	for name, tt := range map[string]struct{ asked, given, want string }{
		"no secret":         {plain, `{"answers":{"Which key?":"a"},"more":1}`, `{"answers":{"Which key?":"a"},"more":1}`},
		"no input given":    {plain, ``, ``},
		"a secret":          {secret, `{"answers":{"Which key?":"a","Which host?":"b"},"annotations":{"Which key?":"a"}}`, `{"answers":{"Which host?":"b","Which key?":"(secret)"}}`},
		"a secret left out": {secret, `{"answers":{"Which host?":"b"}}`, `{"answers":{"Which host?":"b"}}`},
		"another shape":     {secret, `{"answers":["a"]}`, `{"answers":null}`},
	} {
		if got := string(WithoutSecrets(json.RawMessage(tt.asked), json.RawMessage(tt.given))); got != tt.want {
			t.Errorf("%s: %s, want %s", name, got, tt.want)
		}
	}
}
