package httpconfig

import "testing"

func TestAddressParts(t *testing.T) {
	for _, v := range []string{"http://localhost:8080", "https://example.test/api/"} {
		if !BaseURL(v) {
			t.Errorf("invalid base URL %q", v)
		}
	}
	for _, v := range []string{"/local", "file:///tmp", "https://user@example.test", "http://host/path?", "http://host/#", "http://:8080"} {
		if BaseURL(v) {
			t.Errorf("accepted base URL %q", v)
		}
	}
	if !Path("/customers/${id}") {
		t.Error("rejected path template")
	}
	for _, v := range []string{"", "items", "//host", "/items?a", "/items#frag", "/\n"} {
		if Path(v) {
			t.Errorf("accepted path %q", v)
		}
	}
}
