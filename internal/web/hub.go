package web

import (
	"fmt"
	"net/http"
	"sync"
	"time"
)

// Hub fans change notifications out to SSE clients. Events only say that
// something changed; clients refetch what they show, so a dropped event is
// harmless as long as a later one arrives.
type Hub struct {
	mu      sync.Mutex
	version int64
	clients map[chan int64]string // channel -> role
}

func NewHub() *Hub {
	return &Hub{clients: map[chan int64]string{}}
}

func (h *Hub) Publish() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.version++
	for ch := range h.clients {
		select {
		case ch <- h.version:
		default: // an event is already pending for this client
		}
	}
}

func (h *Hub) subscribe(role string) (chan int64, int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	ch := make(chan int64, 1)
	h.clients[ch] = role
	return ch, h.version
}

func (h *Hub) unsubscribe(ch chan int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.clients, ch)
}

// Clients counts connected clients per role ("box", "follower", "control").
func (h *Hub) Clients() map[string]int {
	h.mu.Lock()
	defer h.mu.Unlock()
	counts := map[string]int{}
	for _, role := range h.clients {
		counts[role]++
	}
	return counts
}

func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	role := r.URL.Query().Get("role")
	switch role {
	case "box", "follower", "control":
	default:
		role = "control"
	}
	ch, version := h.subscribe(role)
	defer func() {
		h.unsubscribe(ch)
		if role == "box" {
			h.Publish()
		}
	}()
	if role == "box" {
		// Tablets lead the page layout while no stage screen is connected,
		// so they need to know when it comes and goes.
		h.Publish()
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	// The first event makes a reconnecting client refetch everything it
	// missed while the Wi-Fi was gone.
	fmt.Fprintf(w, "retry: 2000\nevent: change\ndata: %d\n\n", version)
	flusher.Flush()

	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case v := <-ch:
			fmt.Fprintf(w, "event: change\ndata: %d\n\n", v)
		case <-keepalive.C:
			fmt.Fprint(w, ": keepalive\n\n")
		}
		flusher.Flush()
	}
}
