package main

import "testing"

func TestRedisOfflineMatchers(t *testing.T) {
	clearOverrides(t)
	t.Chdir(t.TempDir())
	writeFile(t, "stepport.yaml", `fixtures: .
assertions:
  wait: {interval: 20ms}
  fixtures:
    literal.yaml: {literal: true}
    stock.json: {allowExtraFields: true}
`)
	writeFile(t, "literal.yaml", "item: '#{regex:[}'")
	writeFile(t, "label.txt", "#{regex:[}")
	writeFile(t, "stock.feature", `Feature: Inventory
  Scenario: Check stock
    Then the Redis record "stock" for "sku" should match "./literal.yaml"
    And the Redis record "label" for "sku" should match "label.txt"
    And the Redis record "stock" for "sku" should match "stock.json" within "1s"
`)
	writeFile(t, "stock.json", `{
  "items":[{"extra":"#{absent}","price":"#{number}","sku":"#{regex:^[A-Z]{3}$}"}],
  "label":"#{inventoryMatcher}","escaped":"##{regex:[}","template":"#{regex:[${generated()}}"
}`)
	strictRun(t, 0, "Checked 1 scenario, 3 steps.", "check", "--catalogue", "redis", "stock.feature")
	for _, value := range []string{`"#{regex:[}"`, `"#{bad:name}"`, `"#{unclosed"`, `["#{absent}"]`, `"#{regex}"`} {
		writeFile(t, "stock.json", `{"PRIVATE":`+value+`}`)
		const want = "stock.feature:5: redis.waitMatch: invalid Redis fixture matcher"
		strictRun(t, 1, want, "check", "--catalogue", "redis", "stock.feature")
		strictRun(t, 1, want, "check", "--strict", "--catalogue", "redis", "stock.feature")
	}
}
