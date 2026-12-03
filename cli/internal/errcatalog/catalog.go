// Package errcatalog provides stable error codes (E001, E002, …)
// for everything the CLI surfaces to users, plus per-code lookup
// for `fernsicht doctor --explain Exxx`.
//
// Codes are stable across CLI versions: once published, a code's
// meaning never changes. New errors get new codes; deprecated codes
// stay in the catalog with a "deprecated" note.
//
// Code ranges (per CLI plan §10.2):
//
// E001-E019 and E040-E049 belong to the removed signaling server and are
// deprecated since 0.2: they are no longer emitted but stay explainable.
//
//	E001–E009   network
//	E010–E019   auth
//	E020–E029   wrap (subprocess management)
//	E030–E039   parse (regex / magic prefix)
//	E040–E049   bridge
//	E050–E059   config
//	E060–E069   jobs (local job state)
//	E090–E098   install / update
//	E099        internal
package errcatalog

import (
	"fmt"
	"sort"
	"strings"
)

// Class groups codes for `fernsicht doctor` to print them by section.
type Class string

const (
	ClassNetwork  Class = "network"
	ClassAuth     Class = "auth"
	ClassWrap     Class = "wrap"
	ClassParse    Class = "parse"
	ClassBridge   Class = "bridge"
	ClassConfig   Class = "config"
	ClassInstall  Class = "install"
	ClassInternal Class = "internal"
	ClassJobs     Class = "jobs"
)

// Entry is one cataloged error.
type Entry struct {
	Code    string // "E001", "E010", ...
	Class   Class
	Summary string // one-line user-facing summary
	Cause   string // longer "what's actually happening"
	Hint    string // actionable suggestion
}

var entries = []Entry{
	// --- Network (deprecated: the removed signaling server) ---
	{Code: "E001", Class: ClassNetwork, Summary: "Could not reach signaling server.",
		Cause: "The 0.1 bridge could not connect to the signaling server within its timeout (30s)."},
	{Code: "E002", Class: ClassNetwork, Summary: "TLS handshake failed.",
		Cause: "The signaling server's certificate could not be validated, usually behind a TLS-intercepting proxy."},
	{Code: "E003", Class: ClassNetwork, Summary: "HTTP_PROXY unreachable.",
		Cause: "HTTP_PROXY or HTTPS_PROXY was set, but the proxy rejected the connection to the signaling server or timed out."},

	// --- Auth (deprecated: the removed signaling server) ---
	{Code: "E010", Class: ClassAuth, Summary: "Server rejected join secret.",
		Cause: "The signaling server required a sender join secret and the one supplied did not match."},
	{Code: "E011", Class: ClassAuth, Summary: "Session token expired (12-hour limit).",
		Cause: "The signaling server capped viewer sessions at 12 hours."},

	// --- Wrap (subprocess) ---
	{
		Code: "E020", Class: ClassWrap,
		Summary: "Wrapped command not found.",
		Cause:   "The command you passed after `--` couldn't be found on PATH.",
		Hint:    "Verify the command exists: `which <cmd>`. Use the full path if it's not on PATH.",
	},
	{
		Code: "E021", Class: ClassWrap,
		Summary: "Wrapped command permission denied.",
		Cause:   "The file exists but isn't executable, or the current user lacks permission to exec it.",
		Hint:    "Check permissions: ls -la <cmd>. May need: chmod +x <cmd>.",
	},
	{
		Code: "E022", Class: ClassWrap,
		Summary: "Could not allocate pty.",
		Cause:   "On Linux/macOS, pty allocation failed (sandboxed environment, /dev/ptmx missing, AppArmor / SELinux block, etc.). On Windows, ConPTY isn't supported on this build.",
		Hint:    "Run with --no-pty to fall back to pipe-mode (loses some color/progress in tools that detect tty).",
	},

	// --- Parse ---
	{
		Code: "E030", Class: ClassParse,
		Summary: "Invalid magic-prefix line (--strict-magic).",
		Cause:   "A wrapped command emitted a `__fernsicht__ ...` line with malformed JSON or unknown verb, and --strict-magic was set so this is fatal.",
		Hint:    "Run `fernsicht magic` for the valid syntax. Drop --strict-magic to downgrade to a warning.",
	},
	{
		Code: "E031", Class: ClassParse,
		Summary: "Invalid custom regex pattern.",
		Cause:   "A --pattern flag value or .fernsicht.toml entry contains a regex that doesn't compile.",
		Hint:    "Test your regex with: echo \"sample\" | grep -E 'YOUR_REGEX'. Fernsicht uses Go's RE2 syntax, which doesn't support backreferences (\\1).",
	},

	// --- Bridge (deprecated: the removed WebRTC bridge) ---
	{Code: "E040", Class: ClassBridge, Summary: "Bridge protocol mismatch with server.",
		Cause: "The bridge spoke an older protocol version than the signaling server expected."},
	{Code: "E041", Class: ClassBridge, Summary: "Bridge subprocess died.",
		Cause: "The external bridge binary crashed unexpectedly."},
	{Code: "E042", Class: ClassBridge, Summary: "Bridge in-process panic recovered.",
		Cause: "A bug in the bridge's WebRTC stack triggered a panic; the wrapped command's exit code was preserved."},

	// --- Config ---
	{
		Code: "E050", Class: ClassConfig,
		Summary: ".fernsicht.toml parse error.",
		Cause:   "TOML syntax error in the config file. The error message includes the line number.",
		Hint:    "Validate your TOML at https://www.toml-lint.com/ (or any TOML-aware editor). Common issue: forgetting to quote a string with special characters.",
	},
	{
		Code: "E051", Class: ClassConfig,
		Summary: "Invalid value for setting.",
		Cause:   "A config key has a value of the wrong type or out of range (e.g., a string where a number is expected).",
		Hint:    "Check the schema: see the [run] / [detection] sections in dist-templates / docs.",
	},

	// --- Jobs ---
	{
		Code: "E060", Class: ClassJobs,
		Summary: "State directory not writable.",
		Cause:   "Fernsicht records every job as files under its state directory, and that directory could not be created or written (permissions, read-only filesystem, full disk).",
		Hint:    "Point FERNSICHT_STATE_DIR (or --state-dir) at a writable directory. `fernsicht doctor` shows the resolved path. `run --strict` exits 255 instead of running unrecorded.",
	},
	{
		Code: "E061", Class: ClassJobs,
		Summary: "No such job.",
		Cause:   "The ID or name you passed matches no job in the state directory. The job may have been pruned (30 days by default) or belong to another state directory.",
		Hint:    "List what exists with `fernsicht ls --all`. Check FERNSICHT_STATE_DIR if you use more than one.",
	},

	// --- Install ---
	{
		Code: "E090", Class: ClassInstall,
		Summary: "Binary corrupted (SHA mismatch).",
		Cause:   "An update or install download passed HTTPS but the SHA256 didn't match the published SHA256SUMS. Network corruption, MITM, or a tampered release.",
		Hint:    "Re-download. If the mismatch persists after multiple retries, report at github.com/MuteJester/Fernsicht/issues — could be a release-asset compromise.",
	},

	// --- Internal ---
	{
		Code: "E099", Class: ClassInternal,
		Summary: "Unrecognized internal error.",
		Cause:   "Something we didn't anticipate. Run with --debug for full context.",
		Hint:    "Please report at github.com/MuteJester/Fernsicht/issues with the --debug output.",
	},
}

// deprecatedNote opens the cause of every entry from the removed server.
const deprecatedNote = "deprecated in 0.2: Fernsicht no longer uses a server. "

// deprecatedHint is the hint of every entry from the removed server.
const deprecatedHint = "Nothing to do on 0.2 and later. If you still see this, you are running a 0.1.x binary: reinstall fernsicht."

func init() {
	for i := range entries {
		e := &entries[i]
		if isServerCode(e.Code) {
			e.Cause = "This code is " + deprecatedNote + "It is no longer emitted. It used to mean: " + e.Cause
			e.Hint = deprecatedHint
		}
	}
}

// isServerCode reports whether code is in a range that belonged to the
// removed signaling server (network, auth, bridge).
func isServerCode(code string) bool {
	return (code >= "E001" && code <= "E019") || (code >= "E040" && code <= "E049")
}

// Lookup returns the Entry for code (case-insensitive), or false if
// no such code exists.
func Lookup(code string) (Entry, bool) {
	code = strings.ToUpper(strings.TrimSpace(code))
	for _, e := range entries {
		if e.Code == code {
			return e, true
		}
	}
	return Entry{}, false
}

// All returns every cataloged entry, sorted by code.
func All() []Entry {
	out := make([]Entry, len(entries))
	copy(out, entries)
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}

// Format renders an entry as the standard four-line block:
//
//	error: <summary>
//	cause: <cause>
//	hint:  <hint>
//	docs:  https://github.com/MuteJester/Fernsicht/blob/main/cli/docs/troubleshooting.md
//
// Returns the formatted string (no trailing newline).
func Format(e Entry) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s — %s\n", e.Code, e.Summary)
	fmt.Fprintf(&sb, "  cause: %s\n", e.Cause)
	fmt.Fprintf(&sb, "  hint:  %s\n", e.Hint)
	fmt.Fprintf(&sb, "  docs:  https://github.com/MuteJester/Fernsicht/blob/main/cli/docs/troubleshooting.md")
	return sb.String()
}
