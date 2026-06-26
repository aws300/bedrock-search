package browsertool

import "errors"

// Static errors (err113: avoid inline dynamic errors).
var (
	errActionRequired  = errors.New("action is required")
	errUnknownAction   = errors.New("unknown action")
	errElementNotFound = errors.New("element not found")
	errNoHistoryEntry  = errors.New("no history entry at offset")
	errJSException     = errors.New("js exception")
	errAttachNoSession = errors.New("attach returned no sessionId")
	errNoAutomation    = errors.New("no automation stream for session")
)

// Shared string constants (goconst).
const (
	urlBlank   = "about:blank"
	keyURL     = "url"
	cdpTypeKey = "type"
)
