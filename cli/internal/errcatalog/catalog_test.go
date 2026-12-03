package errcatalog

import (
	"strings"
	"testing"
)

func TestLookup_FindsKnownCodes(t *testing.T) {
	for _, code := range []string{"E001", "E010", "E020", "E099"} {
		if _, ok := Lookup(code); !ok {
			t.Errorf("expected to find %s", code)
		}
	}
}

func TestLookup_CaseInsensitive(t *testing.T) {
	if _, ok := Lookup("e001"); !ok {
		t.Error("lowercase code should match")
	}
	if _, ok := Lookup(" E001 "); !ok {
		t.Error("trimmed whitespace should match")
	}
}

func TestLookup_RejectsUnknown(t *testing.T) {
	if _, ok := Lookup("E999"); ok {
		t.Error("E999 should NOT be in catalog")
	}
	if _, ok := Lookup("garbage"); ok {
		t.Error("garbage should NOT match")
	}
}

func TestAll_ReturnsSortedAndComplete(t *testing.T) {
	all := All()
	if len(all) < 10 {
		t.Errorf("catalog seems sparse; got %d entries", len(all))
	}
	for i := 1; i < len(all); i++ {
		if all[i].Code <= all[i-1].Code {
			t.Errorf("All() not sorted: %q before %q",
				all[i-1].Code, all[i].Code)
		}
	}
}

func TestFormat_HasFourSections(t *testing.T) {
	e, _ := Lookup("E001")
	out := Format(e)
	for _, want := range []string{"E001", "cause:", "hint:", "docs:"} {
		if !strings.Contains(out, want) {
			t.Errorf("Format missing %q in:\n%s", want, out)
		}
	}
}

func TestEachEntry_HasNonEmptyFields(t *testing.T) {
	for _, e := range All() {
		if e.Summary == "" || e.Cause == "" || e.Hint == "" {
			t.Errorf("%s: incomplete entry: %+v", e.Code, e)
		}
		if e.Class == "" {
			t.Errorf("%s: missing Class", e.Code)
		}
	}
}

func TestServerCodesDeprecatedAndJobCodesPresent(t *testing.T) {
	for _, code := range []string{"E001", "E002", "E003", "E040", "E041", "E042"} {
		e, ok := Lookup(code)
		if !ok || !strings.Contains(e.Cause, "deprecated in 1.0: Fernsicht no longer uses a server") {
			t.Errorf("%s: want deprecated entry, got %+v", code, e)
		}
	}
	for code, summary := range map[string]string{"E060": "state directory not writable", "E061": "no such job"} {
		e, ok := Lookup(code)
		if !ok || e.Class != ClassJobs || !strings.EqualFold(strings.TrimSuffix(e.Summary, "."), summary) {
			t.Errorf("%s: got %+v", code, e)
		}
	}
	if e, _ := Lookup("E020"); strings.Contains(e.Cause, "deprecated") {
		t.Error("E020 must not be deprecated")
	}
}

func TestNoEntryPointsAtTheRetiredServer(t *testing.T) {
	for _, e := range All() {
		out := Format(e)
		for _, bad := range []string{"signal.fernsicht.space", "FERNSICHT_JOIN_SECRET", "fernsicht.env", "--bridge-path", "SECURITY.md"} {
			if strings.Contains(out, bad) {
				t.Errorf("%s still mentions %q:\n%s", e.Code, bad, out)
			}
		}
	}
}

func TestDeprecatedHintIsUpgradeOnly(t *testing.T) {
	e, _ := Lookup("E001")
	if e.Hint != "Nothing to do on 1.0 and later. If you still see this, you are running a 0.1.x binary: reinstall fernsicht." {
		t.Errorf("E001 hint = %q", e.Hint)
	}
}

func TestFormatDocsLinkIsTroubleshooting(t *testing.T) {
	e, _ := Lookup("E060")
	if !strings.Contains(Format(e), "docs:  https://github.com/MuteJester/Fernsicht/blob/main/cli/docs/troubleshooting.md") {
		t.Errorf("docs link wrong:\n%s", Format(e))
	}
}
