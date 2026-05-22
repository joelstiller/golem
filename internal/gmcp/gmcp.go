package gmcp

import (
	"encoding/json"
	"sync"
)

// Handler is called when a GMCP package matching its prefix is received.
type Handler func(pkg string, payload json.RawMessage)

// Dispatcher routes incoming GMCP events to registered handlers.
type Dispatcher struct {
	mu       sync.RWMutex
	handlers map[string]Handler // keyed by module prefix e.g. "Char"
	fallback Handler
}

func New(fallback Handler) *Dispatcher {
	return &Dispatcher{
		handlers: make(map[string]Handler),
		fallback: fallback,
	}
}

// Register registers a handler for a module prefix (e.g. "Char", "Room").
func (d *Dispatcher) Register(prefix string, h Handler) {
	d.mu.Lock()
	d.handlers[prefix] = h
	d.mu.Unlock()
}

// Dispatch routes a GMCP event to the appropriate handler.
func (d *Dispatcher) Dispatch(pkg string, rawPayload []byte) {
	var payload json.RawMessage
	if len(rawPayload) > 0 {
		payload = json.RawMessage(rawPayload)
	}

	d.mu.RLock()
	defer d.mu.RUnlock()

	// Try exact match, then module prefix (e.g. "Char.Vitals" → "Char")
	if h, ok := d.handlers[pkg]; ok {
		h(pkg, payload)
		return
	}
	for prefix, h := range d.handlers {
		if len(pkg) > len(prefix) && pkg[:len(prefix)] == prefix && pkg[len(prefix)] == '.' {
			h(pkg, payload)
			return
		}
	}
	if d.fallback != nil {
		d.fallback(pkg, payload)
	}
}
