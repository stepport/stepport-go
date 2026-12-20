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

func writeSnippets(w io.Writer) error {
	// Registration alone supplies the examples. Never load a project config.
	steps, err := builtinSuite().Catalogue()
	if err != nil {
		return err
	}
	snippets := make(map[string]snippet, len(steps))
	for _, step := range steps {
		body, err := snippetBody(step)
		if err != nil {
			return err
		}
		snippets[step.ID] = snippet{
			Scope:       "cucumber,gherkin",
			Prefix:      "sp-" + strings.ReplaceAll(step.ID, ".", "-"),
			Description: step.Usage,
			Body:        body,
		}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(snippets)
}

func snippetBody(step stepport.Step) ([]string, error) {
	re, err := pattern.Compile(step.Pattern)
	if err != nil {
		return nil, err
	}
	// Registration already verified the example. Leave quotes outside each
	// tab stop so typing a replacement preserves the Gherkin string.
	indices := re.FindStringSubmatchIndex(step.Example)
	escape := strings.NewReplacer("\\", "\\\\", "$", "\\$", "}", "\\}").Replace
	n := 0
	slot := func(value string) string {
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
