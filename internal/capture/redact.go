package capture

import (
	"encoding/json"
	"regexp"
	"strings"

	"agent-handoff/internal/model"
)

var (
	sensitiveKeyPattern = regexp.MustCompile(`(?i)(api[_-]?key|access[_-]?token|refresh[_-]?token|secret|password|passwd|authorization|credential|private[_-]?key|^token$)`)
	privateKeyPattern   = regexp.MustCompile(`-----BEGIN (?:RSA|OPENSSH|EC|PGP) PRIVATE KEY-----[\s\S]*?-----END (?:RSA|OPENSSH|EC|PGP) PRIVATE KEY-----`)
	openAIKeyPattern    = regexp.MustCompile(`\bsk-[A-Za-z0-9]{20,}\b`)
	bearerPattern       = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{20,}`)
	assignmentPattern   = regexp.MustCompile(`(?i)\b(api[_-]?key|access[_-]?token|refresh[_-]?token|secret|password|passwd|authorization|credential|token)\s*[:=]\s*[A-Za-z0-9_./+=-]{16,}`)
)

// RedactItems recursively scrubs credential-like values while preserving the
// normalized item schema and all non-sensitive context. It also traverses
// json.RawMessage fields such as tool arguments and attachment data through
// the JSON round-trip.
func RedactItems(items []model.NormalizedItem) ([]model.NormalizedItem, int, error) {
	result := make([]model.NormalizedItem, len(items))
	redactions := 0
	for index, item := range items {
		data, err := json.Marshal(item)
		if err != nil {
			return nil, redactions, err
		}
		var value any
		if err := json.Unmarshal(data, &value); err != nil {
			return nil, redactions, err
		}
		value, count := redactJSONValue(value, "")
		redactions += count
		data, err = json.Marshal(value)
		if err != nil {
			return nil, redactions, err
		}
		if err := json.Unmarshal(data, &result[index]); err != nil {
			return nil, redactions, err
		}
	}
	return result, redactions, nil
}

func redactJSONValue(value any, key string) (any, int) {
	switch typed := value.(type) {
	case map[string]any:
		count := 0
		for childKey, child := range typed {
			if sensitiveKeyPattern.MatchString(childKey) {
				if _, ok := child.(string); ok {
					typed[childKey] = "[REDACTED]"
					count++
					continue
				}
			}
			redacted, childCount := redactJSONValue(child, childKey)
			typed[childKey] = redacted
			count += childCount
		}
		return typed, count
	case []any:
		count := 0
		for index, child := range typed {
			redacted, childCount := redactJSONValue(child, key)
			typed[index] = redacted
			count += childCount
		}
		return typed, count
	case string:
		redacted := typed
		if sensitiveKeyPattern.MatchString(key) {
			return "[REDACTED]", 1
		}
		redacted = privateKeyPattern.ReplaceAllString(redacted, "[REDACTED_PRIVATE_KEY]")
		redacted = openAIKeyPattern.ReplaceAllString(redacted, "[REDACTED_KEY]")
		redacted = bearerPattern.ReplaceAllString(redacted, "Bearer [REDACTED_TOKEN]")
		redacted = assignmentPattern.ReplaceAllStringFunc(redacted, func(match string) string {
			separator := strings.IndexAny(match, ":=")
			if separator < 0 {
				return "[REDACTED]"
			}
			return match[:separator+1] + "[REDACTED]"
		})
		if redacted == typed {
			return typed, 0
		}
		return redacted, 1
	default:
		return value, 0
	}
}
