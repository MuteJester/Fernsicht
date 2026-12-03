package termui

import (
	"strings"
	"testing"
)

func TestHyperlink_NoTermProgram_ReturnsBare(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "")
	t.Setenv("TERM", "")
	t.Setenv("VTE_VERSION", "")
	t.Setenv("NO_COLOR", "")
	got := Hyperlink("text", "https://x")
	if got != "text" {
		t.Errorf("expected bare text without term signal; got %q", got)
	}
}

func TestHyperlink_RespectsNO_COLOR(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "iTerm.app") // would normally support
	t.Setenv("NO_COLOR", "1")
	got := Hyperlink("text", "https://x")
	if got != "text" {
		t.Errorf("NO_COLOR should suppress hyperlink; got %q", got)
	}
}

func TestHyperlink_RecognizedTerm_EmitsOSC8(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM_PROGRAM", "iTerm.app")
	got := Hyperlink("click", "https://x")
	// OSC 8 is ESC ] 8 ; ; <url> ESC \ <text> ESC ] 8 ; ; ESC \
	if !strings.Contains(got, "\x1b]8;;https://x\x1b\\click\x1b]8;;\x1b\\") {
		t.Errorf("expected OSC 8 envelope; got %q", got)
	}
}

func TestHyperlink_KittyTERMSupported(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM_PROGRAM", "")
	t.Setenv("TERM", "xterm-kitty")
	t.Setenv("VTE_VERSION", "")
	got := Hyperlink("x", "https://y")
	if got == "x" {
		t.Errorf("kitty TERM should support OSC 8; got bare text")
	}
}

