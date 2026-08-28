package capture

import (
	"strings"
	"testing"

	"agent-handoff/internal/model"
)

func TestRedactItemsScrubsStructuredAndTextSecrets(t *testing.T) {
	items := []model.NormalizedItem{{
		Kind:     model.ItemKindMessage,
		Role:     model.RoleUser,
		Content:  []model.ContentPart{{Kind: model.ContentKindText, Text: "token=abcdefghijklmnop secret: qwertyuiopasdfgh"}},
		ToolCall: &model.ToolCall{Name: "configure", Arguments: []byte(`{"api_key":"abcdefghijklmnop","path":"README.md"}`)},
	}}
	redacted, count, err := RedactItems(items)
	if err != nil {
		t.Fatal(err)
	}
	if count < 2 {
		t.Fatalf("expected structured and text redactions, got %d", count)
	}
	if strings.Contains(redacted[0].Content[0].Text, "abcdefghijklmnop") || strings.Contains(string(redacted[0].ToolCall.Arguments), "abcdefghijklmnop") {
		t.Fatalf("secret survived redaction: %+v", redacted[0])
	}
	if !strings.Contains(string(redacted[0].ToolCall.Arguments), "README.md") {
		t.Fatal("non-sensitive tool argument was changed")
	}
}

func TestRedactItemsScrubsPrivateKeyAndBearer(t *testing.T) {
	items := []model.NormalizedItem{{
		Kind:    model.ItemKindMessage,
		Role:    model.RoleUser,
		Content: []model.ContentPart{{Kind: model.ContentKindText, Text: "Bearer abcdefghijklmnopqrstuvwxyz123456 and -----BEGIN RSA PRIVATE KEY-----\nsecret\n-----END RSA PRIVATE KEY-----"}},
	}}
	redacted, _, err := RedactItems(items)
	if err != nil {
		t.Fatal(err)
	}
	text := redacted[0].Content[0].Text
	if strings.Contains(text, "BEGIN RSA PRIVATE KEY") || strings.Contains(text, "abcdefghijklmnopqrstuvwxyz123456") {
		t.Fatalf("credential survived redaction: %s", text)
	}
}
