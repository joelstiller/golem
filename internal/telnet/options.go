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
)

// Telnet option codes
const (
	OptEcho           = 1
	OptSuppressGoAhead = 3
	OptNAWS           = 31  // negotiate about window size
	OptMCCP2          = 86  // mud client compression protocol v2
	OptGMCP           = 201 // generic mud communication protocol
)
