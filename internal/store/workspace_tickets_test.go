package store

import (
	"strings"
	"testing"
)

func TestTicketURL(t *testing.T) {
	const base = "https://issues.example/{ticketKey}"
	limit := base + strings.Repeat("字", 512-len(base))
	for _, template := range []string{"", base, limit, "http://localhost:8000/?q={ticketKey}"} {
		if !ValidTicketURLTemplate(template) {
			t.Errorf("rejected %q", template)
		}
	}
	for _, template := range []string{"javascript:{ticketKey}", "//host/{ticketKey}", "https:///bad/{ticketKey}", "https://host/", limit + "字"} {
		if ValidTicketURLTemplate(template) {
			t.Errorf("accepted %q", template)
		}
	}
	if got := TicketURL(base+"?q={ticketKey}", "a/b &+#"); got != "https://issues.example/a%2Fb%20%26%2B%23?q=a%2Fb%20%26%2B%23" {
		t.Fatal(got)
	}
}
