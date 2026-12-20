package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/pattern"
)

type snippet struct {
	Scope       string   `json:"scope"`
	Prefix      string   `json:"prefix"`
	Description string   `json:"description"`
	Body        []string `json:"body"`
}

func runSnippets(args []string, stdout, stderr io.Writer) int {
	args, selected, err := authoringArgs(args)
	if err != nil {
		return write(stderr, usage, 2)
	}
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		return write(stdout, usage, 0)
	}
	if len(args) > 1 || len(args) == 1 && args[0] != "--guided" {
		return write(stderr, usage, 2)
	}
	if err := exportSnippets(stdout, len(args) == 1, selected); err != nil {
		return write(stderr, "stepport snippets: cannot export snippets\n", 1)
	}
	return 0
}

func snippetPrefix(id string) string {
	return "sp-" + strings.ReplaceAll(id, ".", "-")
}

func (f stepFamily) prefix(id string) string {
	_, action, _ := strings.Cut(id, ".")
	// Keep the family just once, e.g. sp-send and sp-window-exact.
	prefix := "sp-" + f.ID
	action = strings.TrimPrefix(action, f.ID)
	if action == "" {
		return prefix
	}
	return prefix + "-" + strings.ToLower(action[:1]) + action[1:]
}

func exportSnippets(w io.Writer, guided bool, selected catalogues) error {
	guide, err := loadGuide(selected...)
	if err != nil {
		return err
	}
	first := make(map[string]string, len(guide.families))
	for _, family := range guide.families {
		first[family.ID] = snippetPrefix(family.Steps[0])
	}
	snippets := make(map[string]any, len(guide.steps))
	for _, family := range guide.families {
		var related []string
		for _, name := range family.Related {
			related = append(related, first[name])
		}
		for _, id := range family.Steps {
			step := guide.steps[id]
			body, err := exampleLines(step, true)
			if err != nil {
				return err
			}
			s := snippet{
				Scope:       "cucumber,gherkin",
				Prefix:      snippetPrefix(id),
				Description: fmt.Sprintf("[%s] %s %s Related: %s.", family.ID, purpose(step), family.Scope, strings.Join(related, ", ")),
				Body:        body,
			}
			snippets[id] = s
			if guided {
				snippets[id] = struct {
					snippet
					Prefix []string `json:"prefix"`
				}{s, []string{s.Prefix, family.prefix(id)}}
			}
		}
	}
	if guided {
		guide.addStarters(snippets)
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(snippets)
}

// The two complete features use the same examples as individual completions.
// Override only the values that differ for the health endpoint and second mock.
func (g stepGuide) addStarters(snippets map[string]any) {
	line := func(id string) string { return escapeSnippet(g.steps[id].Example) }
	withValue := func(id, value string) string {
		return strings.NewReplacer("{string}", `"`+value+`"`, "{int}", value).Replace(g.steps[id].Pattern)
	}
	snippets["starter.health"] = snippet{
		Scope: "cucumber,gherkin", Prefix: "sp-health",
		Description: "Start a complete health feature with the examples/http configuration and fixture. Set EXAMPLE_URL for the CLI.",
		Body: []string{
			"Feature: Service health", "", "  Scenario: The service is up",
			"    When " + withValue("httpclient.send", "health"),
			"    Then " + withValue("httpclient.status", "200"),
			"    And " + withValue("httpclient.body", "health.json"),
		},
	}
	snippets["starter.payment"] = snippet{
		Scope: "cucumber,gherkin", Prefix: "sp-payment",
		Description: "Start a complete payment feature with the acceptance configuration, fixtures, Playground and dedicated customer and bank mocks.",
		Body: []string{
			"Feature: Payment authorization", "", "  Scenario: Successfully authorize a payment",
			"    Given " + line("context.uuid"),
			"    And " + line("httpmock.enable"),
			"    And " + withValue("httpmock.enable", "authorize-payment"),
			"    When " + line("httpclient.sendFile"),
			"    Then " + line("httpclient.status"),
			"    And " + line("httpclient.body"),
			"    And " + line("httpclient.save"),
			"    And " + line("httpmock.once"),
		},
	}
}

func escapeSnippet(text string) string {
	return strings.NewReplacer("\\", "\\\\", "$", "\\$", "}", "\\}").Replace(text)
}

// Render one source for both the plain CLI example and the editable snippet.
func exampleLines(step stepport.Step, editable bool) ([]string, error) {
	re, err := pattern.Compile(step.Pattern)
	if err != nil {
		return nil, err
	}
	// Registration already verified the example. Leave quotes outside each
	// tab stop so typing a replacement preserves the Gherkin string.
	indices := re.FindStringSubmatchIndex(step.Example)
	escape := func(s string) string {
		if editable {
			return escapeSnippet(s)
		}
		return s
	}
	n := 0
	slot := func(value string) string {
		if !editable {
			return value
		}
		n++
		return fmt.Sprintf("${%d:%s}", n, escape(value))
	}
	var line strings.Builder
	pos := 0
	for i := 2; i < len(indices); i += 2 {
		start, end := indices[i], indices[i+1]
		if step.Example[start] == '"' {
			start++
			end--
		}
		line.WriteString(escape(step.Example[pos:start]))
		line.WriteString(slot(step.Example[start:end]))
		pos = end
	}
	line.WriteString(escape(step.Example[pos:]))
	body := []string{line.String()}

	// The catalogue contains only step text. Keep the arguments in sync
	// with the passing payment examples in TestSnippetPaymentExamples.
	row := func(name, value string) string {
		return "  | " + slot(name) + " | " + slot(value) + " |"
	}
	doc := func(format, content string) []string {
		body = append(body, "  \"\"\""+format)
		for line := range strings.SplitSeq(content, "\n") {
			body = append(body, "  "+escape(line))
		}
		return append(body, "  \"\"\"")
	}
	const header = "  | name | value |"
	switch step.ID {
	case "httpclient.openStream":
		return append(body, header, row("format", "sse"), row("total", "5s"), row("first", "2s"), row("idle", "3s"), row("bytes", "2048"), row("recordBytes", "256"), row("records", "3")), nil
	case "httpclient.form":
		return append(body, header, row("tag", "café + 10%"), row("tag", "a&b=c")), nil
	case "httpclient.multipart":
		part := func(name, media, value, file string) string {
			return "  | " + slot(name) + " | " + slot(media) + " | " + slot(value) + " | " + slot(file) + " |"
		}
		return append(body, "  | name | type | value | file |", part("note", "text/plain", "first", ""), part("note", "text/plain", "café", ""), part("file", "application/octet-stream", "", "uploads/sample.bin"), part("file", "application/octet-stream", "", "uploads/empty.bin")), nil
	case "httpclient.headers":
		return append(body, header, row("X-Channel", "mobile")), nil
	case "httpclient.cookies":
		return append(body, header, row("locale", "pt-BR")), nil
	case "httpclient.query":
		return append(body, header, row("tag", "payment"), row("tag", "trial")), nil
	case "httpclient.concurrent":
		return doc("yaml", `- name: first
  target: create-payment
  file: requests/payment.json
  headers: {Idempotency-Key: "${key}"}
  timeout: 4s
- name: second
  target: create-payment
  file: requests/payment.json
  headers: {Idempotency-Key: "${key}"}
  timeout: 4s`), nil
	case "httpclient.sendInline":
		return doc("json", `{"customerId":"${customerId}","amount":0,"currency":"BRL"}`), nil
	case "httpmock.enableInline":
		return doc("json", `{"status":200,"headers":{"Content-Type":"application/json"},"bodyText":"{"}`), nil
	case "httpmock.define":
		return doc("yaml", `provider: bank
request:
  method: POST
  path: "/probe/${customerId}"
  headers: {X-Channel: mobile}
  cookies: {locale: pt-BR}
  query: {tag: trial}
  json: {amount: 1250, customerId: "${customerId}"}
response:
  status: 201
  headers: {X-Receipt: "${customerId}"}
  cookies: {region: BR}
  json: {acceptedAmount: 1250}`), nil
	}
	return body, nil
}
