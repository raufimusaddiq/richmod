package telegram

import (
	"strings"
)

func untrustedTagName(wrapped string) string {
	start := strings.Index(wrapped, "<") + 1
	return wrapped[start:strings.Index(wrapped, ">")]
}
