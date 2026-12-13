package pattern

import (
	"slices"
	"testing"
)

func TestValues(t *testing.T) {
	re, err := Compile("I sent ({string}) for {int}.")
	if err != nil {
		t.Fatal(err)
	}
	args, err := Values(re, `I sent ("a\"b\\c") for 9007199254740993.`)
	if err != nil || !slices.Equal(args, []string{`a"b\c`, "9007199254740993"}) {
		t.Fatalf("%q, %v", args, err)
	}
	for _, text := range []string{`I sent ("") for 1.`, `I sent ("a") for -1.`, `I sent ("a") for 1!`, `I sent ("a\n") for 1.`} {
		if _, err := Values(re, text); err == nil {
			t.Errorf("unexpected match for %q", text)
		}
	}
	if _, err := Compile("I pay {number}"); err == nil {
		t.Error("accepted unsupported slot")
	}
}
