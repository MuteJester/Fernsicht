package main

import (
	"runtime/debug"
	"testing"
)

func TestVersionFromBuildInfo(t *testing.T) {
	bi := &debug.BuildInfo{Main: debug.Module{Version: "v1.0.1-0.20261205101500-a1c9e2f3b4d5"},
		Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "a1c9e2f3b4d5e6f7"}, {Key: "vcs.time", Value: "2026-12-05T10:15:00Z"}}}
	v, c, d := buildVersion("0.0.0-dev", "dev", "unknown", bi, true)
	if v != "1.0.1-0.20261205101500-a1c9e2f3b4d5" || c != "a1c9e2f" || d != "2026-12-05T10:15:00Z" {
		t.Errorf("go install @main: %q %q %q", v, c, d)
	}
	local := &debug.BuildInfo{Main: debug.Module{Version: "(devel)"},
		Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "0123456789ab"}, {Key: "vcs.modified", Value: "true"}}}
	if v, c, _ := buildVersion("0.0.0-dev", "dev", "unknown", local, true); v != "0.0.0-dev" || c != "0123456-dirty" {
		t.Errorf("local build: %q %q", v, c)
	}
	if v, c, d := buildVersion("1.0.0", "abc1234", "2026-12-20", bi, true); v != "1.0.0" || c != "abc1234" || d != "2026-12-20" {
		t.Errorf("release build changed: %q %q %q", v, c, d)
	}
	// go install @main: module-cache builds carry no vcs settings.
	inst := &debug.BuildInfo{Main: debug.Module{Version: "v0.1.3-0.20261205101500-a1c9e2f3b4d5"}}
	if v, c, d := buildVersion("0.0.0-dev", "dev", "unknown", inst, true); v != "0.1.3-0.20261205101500-a1c9e2f3b4d5" || c != "a1c9e2f" || d != "2026-12-05T10:15:00Z" {
		t.Errorf("pseudo-version: %q %q %q", v, c, d)
	}
	if v, _, _ := buildVersion("0.0.0-dev", "dev", "unknown", nil, false); v != "0.0.0-dev" {
		t.Errorf("no build info: %q", v)
	}
}
