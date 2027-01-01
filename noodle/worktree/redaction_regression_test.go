package worktree

import (
	"strings"
	"testing"
)

func TestCommandErrorRedactsNestedEscapedJSONSecrets(t *testing.T) {
	quote := string(rune(34))
	backslash := string(rune(92))
	jsonWithSecrets := func(suffix string) string {
		return `{"access_token":"json-access-` + suffix + `","refreshToken":"json-refresh-` + suffix + `","client_secret":"json-client-` + suffix + `"}`
	}
	escapedJSON := func(value string, layers int) string {
		replacement := strings.Repeat(backslash, layers) + quote
		return strings.ReplaceAll(value, quote, replacement)
	}

	flat := jsonWithSecrets("flat")
	oneLevel := escapedJSON(jsonWithSecrets("one"), 1)
	doubleEscaped := escapedJSON(jsonWithSecrets("double"), 2)
	input := strings.Join([]string{
		`fatal: https://user:url-secret@example.invalid/repo`,
		`Authorization: Bearer bearer-secret`,
		`token=api-secret`,
		`access_token=underscore-secret`,
		`accessToken: camel-secret`,
		`access_token: "yaml-secret"`,
		flat,
		`nested: ` + oneLevel,
		`outer: {\"payload\":\"` + doubleEscaped + `\"}`,
		`Unable to access`,
	}, "\n")

	output := redactCommandOutput(input)
	for _, leaked := range []string{
		"user:url-secret",
		"bearer-secret",
		"api-secret",
		"underscore-secret",
		"camel-secret",
		"yaml-secret",
		"json-access-flat",
		"json-refresh-flat",
		"json-client-flat",
		"json-access-one",
		"json-refresh-one",
		"json-client-one",
		"json-access-double",
		"json-refresh-double",
		"json-client-double",
	} {
		if strings.Contains(output, leaked) {
			t.Fatalf("command output leaked %q: %q", leaked, output)
		}
	}
	if !strings.Contains(output, "Unable to access") {
		t.Fatalf("redaction removed non-secret diagnostic: %q", output)
	}
}
