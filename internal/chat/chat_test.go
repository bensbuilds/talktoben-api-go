package chat

import (
	"strings"
	"testing"
)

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

func TestValidateTable(t *testing.T) {
	user := func(s string) Message { return Message{Role: RoleUser, Content: s} }
	asst := func(s string) Message { return Message{Role: RoleAssistant, Content: s} }
	runes := func(n int) string { return strings.Repeat("a", n) }

	manyMessages := make([]Message, 0, MaxMessages+1)
	for i := 0; i <= MaxMessages; i++ {
		if i%2 == 0 {
			manyMessages = append(manyMessages, user("q"))
		} else {
			manyMessages = append(manyMessages, asst("a"))
		}
	}

	// Seven 4000-rune messages exceed MaxTotalRunes (24,000) without hitting the per-message cap.
	var bulky []Message
	for i := 0; i < 7; i++ {
		if i%2 == 0 {
			bulky = append(bulky, user(runes(MaxMessageRunes)))
		} else {
			bulky = append(bulky, asst(runes(MaxMessageRunes)))
		}
	}

	tests := []struct {
		name    string
		req     Request
		wantErr string
	}{
		{"valid multi-turn", Request{Messages: []Message{user("a"), asst("b"), user("c")}}, ""},
		{"audience with digits and hyphen", Request{Audience: " acme-2 ", Messages: []Message{user("hi")}}, ""},
		{"audience too long", Request{Audience: strings.Repeat("a", 65), Messages: []Message{user("hi")}}, "audience is too long"},
		{"audience bad char", Request{Audience: "a_b", Messages: []Message{user("hi")}}, "lowercase slug"},
		{"audience starts with digit", Request{Audience: "1abc", Messages: []Message{user("hi")}}, "start with a letter"},
		{"audience starts with hyphen", Request{Audience: "-abc", Messages: []Message{user("hi")}}, "start with a letter"},
		{"no messages", Request{}, "messages is required"},
		{"too many messages", Request{Messages: manyMessages}, "at most"},
		{"bad role", Request{Messages: []Message{{Role: "system", Content: "x"}}}, "role must be"},
		{"empty content", Request{Messages: []Message{user("   ")}}, "content is empty"},
		{"message too long", Request{Messages: []Message{user(runes(MaxMessageRunes + 1))}}, "exceeds"},
		{"roles do not alternate", Request{Messages: []Message{user("a"), user("b")}}, "alternate"},
		{"conversation too long", Request{Messages: bulky}, "conversation exceeds"},
		{"first not user", Request{Messages: []Message{asst("a"), user("b")}}, "first message"},
		{"last not user", Request{Messages: []Message{user("a"), asst("b")}}, "last message"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Validate(tt.req)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Validate() error = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestLastUserText(t *testing.T) {
	if got := LastUserText(nil); got != "" {
		t.Fatalf("LastUserText(nil) = %q", got)
	}
	got := LastUserText([]Message{{Role: RoleUser, Content: "first"}, {Role: RoleUser, Content: "  last \n"}})
	if got != "last" {
		t.Fatalf("LastUserText() = %q, want last", got)
	}
}
