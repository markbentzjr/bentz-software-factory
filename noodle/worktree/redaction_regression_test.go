package worktree

import (
	"encoding/json"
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

func TestCommandErrorRedactsEscapedQuotesAndBackslashesInsideJSONSecrets(t *testing.T) {
	input := `nested: {\"access_token\":\"probe-before\\\"probe-after\"}`
	output := redactCommandOutput(input)
	if strings.Contains(output, "probe-before") || strings.Contains(output, "probe-after") {
		t.Fatalf("escaped quote inside secret leaked through redaction: %q", output)
	}

	inner, err := json.Marshal(map[string]string{
		"access_token":  `quoted-before\"quoted-after`,
		"client_secret": `backslash-before\backslash-after`,
	})
	if err != nil {
		t.Fatalf("marshal inner secret json: %v", err)
	}
	embedded := escapeJSONStringContent(string(inner))
	output = redactCommandOutput("nested: " + embedded)
	for _, leaked := range []string{"quoted-before", "quoted-after", "backslash-before", "backslash-after"} {
		if strings.Contains(output, leaked) {
			t.Fatalf("serializer-generated escaped secret leaked %q: %q", leaked, output)
		}
	}

	outer, err := json.Marshal(map[string]string{"payload": string(inner)})
	if err != nil {
		t.Fatalf("marshal outer secret json: %v", err)
	}
	output = redactCommandOutput("outer: " + escapeJSONStringContent(string(outer)))
	for _, leaked := range []string{"quoted-before", "quoted-after", "backslash-before", "backslash-after"} {
		if strings.Contains(output, leaked) {
			t.Fatalf("doubly embedded serializer-generated secret leaked %q: %q", leaked, output)
		}
	}

	doublyEscapedObject := escapeJSONStringContent(escapeJSONStringContent(string(inner)))
	output = redactCommandOutput("double: " + doublyEscapedObject)
	for _, leaked := range []string{"quoted-before", "quoted-after", "backslash-before", "backslash-after"} {
		if strings.Contains(output, leaked) {
			t.Fatalf("standalone doubly escaped secret leaked %q: %q", leaked, output)
		}
	}
}
