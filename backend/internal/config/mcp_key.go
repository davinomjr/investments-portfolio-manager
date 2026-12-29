package config

import (
	"fmt"
	"os"
	"regexp"
	"strings"
)

const mcpKeyEnv = "MCP_KEY_SHA256"

var mcpKeyShape = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)

// LoadMCPKey returns the SHA-256 of the connector key in lower-case hex. An
// absent variable and a malformed one both return "", which keeps the
// connector off. The error names the variable, never its value.
func LoadMCPKey() (string, error) {
	return parseMCPKey(os.Getenv(mcpKeyEnv))
}

func parseMCPKey(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if !mcpKeyShape.MatchString(raw) {
		return "", fmt.Errorf("%s must be 64 hex characters; the connector stays off", mcpKeyEnv)
	}
	return strings.ToLower(raw), nil
}
