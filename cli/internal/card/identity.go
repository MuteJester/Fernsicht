package card

// Who names an agent or person acting on a job. It comes from the
// environment and is a label, not authentication: any process of the
// same user can claim any name.
type Who struct {
	Kind    string `json:"kind"`              // claude-code, codex, terminal, mcp, or FERNSICHT_AGENT
	Session string `json:"session,omitempty"` // the agent's session or thread id
	ViaMCP  bool   `json:"via_mcp,omitempty"` // acted through `fernsicht mcp`
}

// WhoFromEnv identifies the caller from its environment.
func WhoFromEnv(getenv func(string) string) Who {
	w := Who{ViaMCP: getenv("FERNSICHT_VIA") == "mcp"}
	switch {
	case getenv("CODEX_THREAD_ID") != "":
		w.Kind, w.Session = "codex", plainID(getenv("CODEX_THREAD_ID"))
	case getenv("CLAUDECODE") == "1":
		w.Kind, w.Session = "claude-code", plainID(getenv("CLAUDE_CODE_SESSION_ID"))
	case w.ViaMCP:
		w.Kind = "mcp"
	default:
		w.Kind = "terminal"
	}
	if a := getenv("FERNSICHT_AGENT"); a != "" && validName(a) {
		w.Kind = a
	}
	return w
}

// plainID keeps a session id printable on a card: at most 128
// characters of [A-Za-z0-9._-], anything else replaced with _. Real
// ids (UUIDs) pass unchanged.
func plainID(s string) string {
	r := []rune(s)
	if len(r) > 128 {
		r = r[:128]
	}
	for i, c := range r {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
			r[i] = '_'
		}
	}
	return string(r)
}

// PlainID reports whether s is already a plain session id.
func PlainID(s string) bool { return s != "" && plainID(s) == s }

func validName(s string) bool {
	if len(s) > 32 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.') {
			return false
		}
	}
	return true
}

// String is the short form shown on cards: kind, the first 8
// characters of the session, and "via mcp".
func (w Who) String() string {
	s := w.Kind
	if w.Session != "" {
		id := w.Session
		if len(id) > 8 {
			id = id[:8]
		}
		s += " " + id
	}
	if w.ViaMCP && w.Kind != "mcp" {
		s += " via mcp"
	}
	return s
}

// Same reports whether w and o are the same agent: same kind and
// session (how it reached fernsicht does not matter).
func (w Who) Same(o Who) bool { return w.Kind == o.Kind && w.Session == o.Session }
