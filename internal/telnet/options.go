package telnet

// Telnet command bytes
const (
	IAC  = 255
	DONT = 254
	DO   = 253
	WONT = 252
	WILL = 251
	SB   = 250 // subnegotiation begin
	SE   = 240 // subnegotiation end
	NOP  = 241
	GA   = 249 // go ahead
	EOR  = 239 // end of record — prompt terminator (RFC 885)
)

// Telnet option codes
const (
	OptEcho           = 1
	OptSuppressGoAhead = 3
	OptEOR            = 25 // negotiate end-of-record; server then sends IAC EOR at prompt end
	OptNAWS           = 31  // negotiate about window size
	OptMCCP2          = 86  // mud client compression protocol v2
	OptGMCP           = 201 // generic mud communication protocol
)
