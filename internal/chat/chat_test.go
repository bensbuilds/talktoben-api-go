package chat

import "testing"

func TestValidateAcceptsShortTranscript(t *testing.T) {
	err := Validate(Request{Messages: []Message{
		{Role: RoleUser, Content: "What have you built recently?"},
	}})
	if err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestValidateRejectsEmptyAndBadRoles(t *testing.T) {
	cases := []struct {
		name string
		req  Request
	}{
		{name: "empty", req: Request{}},
		{name: "blank content", req: Request{Messages: []Message{{Role: RoleUser, Content: "  "}}}},
		{name: "bad role", req: Request{Messages: []Message{{Role: "system", Content: "hi"}}}},
		{name: "starts with assistant", req: Request{Messages: []Message{{Role: RoleAssistant, Content: "hi"}}}},
		{name: "ends with assistant", req: Request{Messages: []Message{
			{Role: RoleUser, Content: "hi"},
			{Role: RoleAssistant, Content: "hello"},
		}}},
		{name: "same role twice", req: Request{Messages: []Message{
			{Role: RoleUser, Content: "one"},
			{Role: RoleUser, Content: "two"},
		}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := Validate(tc.req); err == nil {
				t.Fatal("Validate() succeeded, want an error")
			}
		})
	}
}

func TestValidateRejectsOversizedMessage(t *testing.T) {
	content := make([]rune, MaxMessageRunes+1)
	for i := range content {
		content[i] = 'a'
	}
	err := Validate(Request{Messages: []Message{{Role: RoleUser, Content: string(content)}}})
	if err == nil {
		t.Fatal("Validate() succeeded, want an oversized-message error")
	}
}

func TestValidateAudienceSlug(t *testing.T) {
	ok := Request{
		Audience: "example",
		Messages: []Message{{Role: RoleUser, Content: "Hi"}},
	}
	if err := Validate(ok); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	bad := Request{
		Audience: "Example",
		Messages: []Message{{Role: RoleUser, Content: "Hi"}},
	}
	if err := Validate(bad); err == nil {
		t.Fatal("Validate() succeeded for uppercase audience")
	}
}
