package turns

import (
	"testing"

	"github.com/yetone/alma/server-go/ai"
)

// A hired bot writes first; its history still has to open with the user.
func TestHistoryOpensWithTheUser(t *testing.T) {
	msg := func(role string) ai.ModelMessage {
		return ai.ModelMessage{Role: role, Parts: []ai.ModelPart{{Type: "text", Text: role}}}
	}
	for _, tc := range []struct{ in, want []string }{
		{[]string{"assistant", "user"}, []string{"user", "assistant", "user"}},
		{[]string{"system", "assistant", "user"}, []string{"system", "user", "assistant", "user"}},
		{[]string{"user", "assistant"}, []string{"user", "assistant"}},
		{[]string{"system"}, []string{"system"}},
		{nil, nil},
	} {
		var in []ai.ModelMessage
		for _, r := range tc.in {
			in = append(in, msg(r))
		}
		out := openWithUser(in)
		if len(out) != len(tc.want) {
			t.Fatalf("%v → %d messages", tc.in, len(out))
		}
		for i := range out {
			if out[i].Role != tc.want[i] {
				t.Errorf("%v → %v at %d", tc.in, out[i].Role, i)
			}
		}
	}
}
