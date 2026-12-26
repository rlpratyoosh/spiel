package game

import "encoding/json"

func DefaultConfig(schema []ConfigField) (json.RawMessage, error) {
	defaults := make(map[string]any, len(schema))
	for _, field := range schema {
		defaults[field.Key] = field.Default
	}
	return json.Marshal(defaults)
}
