package sparrowschema

// StatusCode is a core status code (core 8): a reserved sigil from 0 to 22
// with the same meaning in every facet. Codes 0-16 are gRPC's.
type StatusCode struct {
	Code    uint64
	Name    string
	Meaning string
	Retry   string
}

// StatusCodes is the core status code table of the pinned Sparrow commit,
// in code order. std/sparrow keeps its own copy; a test compares the two,
// and this one with the pinned status.json.
var StatusCodes = []StatusCode{
	{0, "ok", "Success.", "—"},
	{1, "cancelled", "The caller cancelled.", "No"},
	{2, "unknown", "Error with no better code.", "Maybe"},
	{3, "invalid_argument", "Input failed validation.", "No"},
	{4, "deadline_exceeded", "The deadline passed.", "Yes, with a longer deadline"},
	{5, "not_found", "A named resource does not exist.", "No"},
	{6, "already_exists", "Create conflicted with an existing resource.", "No"},
	{7, "permission_denied", "Authenticated but not allowed.", "No"},
	{8, "resource_exhausted", "Rate limit, quota, `maxConcurrentCalls` or `maxStreams` hit.", "Yes, with backoff"},
	{9, "failed_precondition", "System not in the required state.", "No"},
	{10, "aborted", "Concurrency conflict.", "Yes"},
	{11, "out_of_range", "Value outside the valid range.", "No"},
	{12, "unimplemented", "Method unknown or retired.", "No"},
	{13, "internal", "Callee bug.", "No"},
	{14, "unavailable", "Temporarily unavailable.", "Yes, with backoff"},
	{15, "data_loss", "Data lost or corrupted, such as a failed hash check.", "No"},
	{16, "unauthenticated", "Credential missing, invalid or expired.", "After re-auth"},
	{17, "protocol_error", "Malformed message or broken rule of this spec.", "No"},
	{18, "schema_mismatch", "IDs or hash do not match the peer's schema.", "After reloading the schema"},
	{19, "unsupported_version", "No common protocol version.", "No"},
	{20, "not_ready", "Call arrived before `Ready`.", "Yes"},
	{21, "going_away", "Peer is shutting down (`GoAway`).", "Yes, on a new session"},
	{22, "message_too_large", "Exceeded `maxMessageSize`.", "No"},
}

// Reserved status codes and transport limits (core 5.6, 8).
const (
	// FirstReservedStatus to LastReservedStatus are kept for later core
	// versions.
	FirstReservedStatus uint64 = 23
	LastReservedStatus  uint64 = 31
	// WebSocketReasonMaxBytes and WebTransportReasonMaxBytes bound a close
	// reason, in bytes of UTF-8.
	WebSocketReasonMaxBytes    = 123
	WebTransportReasonMaxBytes = 1024
)

// StatusByName returns the core status code with a name.
func StatusByName(name string) (StatusCode, bool) {
	for _, c := range StatusCodes {
		if c.Name == name {
			return c, true
		}
	}
	return StatusCode{}, false
}

// WebSocketCloseCode is the WebSocket close code that carries a core
// status code: 1000 for ok, otherwise 4000 plus the code (core 8).
func WebSocketCloseCode(code uint64) uint64 {
	if code == 0 {
		return 1000
	}
	return 4000 + code
}
