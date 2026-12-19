package ws

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/knnedy/procstream/internal/metrics"
	"github.com/knnedy/procstream/internal/proc"
)

// Payload is the complete JSON object broadcast to every client on each tick.
// Embeds metrics.Snapshot so its fields appear inline in the JSON output.
type Payload struct {
	metrics.Snapshot
	Processes   []proc.Entry `json:"processes"`
	Connections int          `json:"connections"`
}

// initMessage is sent once to a client immediately after they connect.
type initMessage struct {
	Type       string              `json:"type"`
	SystemInfo *metrics.SystemInfo `json:"systemInfo"`
}

// client represents one connected browser tab
type client struct {
	conn *websocket.Conn
	send chan []byte
}

// Hub manages all active WebSocket connections and the metrics ticker.
type Hub struct {
	mu         sync.RWMutex
	clients    map[*client]struct{}
	interval   time.Duration
	systemInfo *metrics.SystemInfo
}

func NewHub(interval time.Duration) *Hub {
	sysInfo, err := metrics.CollectSystemInfo()
	if err != nil {
		log.Printf("system info collect error: %v", err)
		sysInfo = &metrics.SystemInfo{}
	}

	return &Hub{
		clients:    make(map[*client]struct{}),
		interval:   interval,
		systemInfo: sysInfo,
	}
}

// Run starts the metrics ticker
func (h *Hub) Run() {
	ticker := time.NewTicker(h.interval)
	defer ticker.Stop()

	for range ticker.C {
		snap, err := metrics.Collect()
		if err != nil {
			log.Printf("metrics collect error: %v", err)
			continue
		}

		processes, err := proc.List()
		if err != nil {
			log.Printf("proc list error: %v", err)
			continue
		}

		h.mu.RLock()
		connections := len(h.clients)
		h.mu.RUnlock()

		data, err := json.Marshal(Payload{
			Snapshot:    *snap,
			Processes:   processes,
			Connections: connections,
		})
		if err != nil {
			log.Printf("json marshal error: %v", err)
			continue
		}

		h.broadcast(data)
	}
}

func (h *Hub) broadcast(data []byte) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	for c := range h.clients {
		select {
		case c.send <- data:
		default:
			log.Printf("client send buffer full, dropping frame")
		}
	}
}

func (h *Hub) register(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.clients[c] = struct{}{}
	log.Printf("client connected - total: %d", len(h.clients))
}

func (h *Hub) unregister(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.clients[c]; ok {
		delete(h.clients, c)
		close(c.send)
		log.Printf("client disconnected - total: %d", len(h.clients))
	}
}

// ServeWS upgrades an HTTP request to a WebSocket connection
func (h *Hub) ServeWS(w http.ResponseWriter, r *http.Request) {
	// Cross-origin pages are refused; the Next dev server is allowed in development.
	var opts websocket.AcceptOptions
	if os.Getenv("PROCSTREAM_ENV") == "development" {
		opts.OriginPatterns = []string{"localhost:3000"}
	}
	conn, err := websocket.Accept(w, r, &opts)
	if err != nil {
		log.Printf("websocket accept error: %v", err)
		return
	}

	c := &client{
		conn: conn,
		send: make(chan []byte, 8),
	}

	h.register(c)
	defer h.unregister(c)

	if err := h.sendSystemInfo(c); err != nil {
		log.Printf("system info send error: %v", err)
		return
	}

	go c.readPump()
	c.writePump()
}

func (h *Hub) sendSystemInfo(c *client) error {
	data, err := json.Marshal(initMessage{
		Type:       "init",
		SystemInfo: h.systemInfo,
	})
	if err != nil {
		return err
	}
	c.send <- data
	return nil
}

func (c *client) writePump() {
	ctx := context.Background()
	for data := range c.send {
		if err := c.conn.Write(ctx, websocket.MessageText, data); err != nil {
			log.Printf("websocket write error: %v", err)
			return
		}
	}
}

func (c *client) readPump() {
	ctx := context.Background()
	defer c.conn.Close(websocket.StatusNormalClosure, "")
	for {
		if _, _, err := c.conn.Read(ctx); err != nil {
			return
		}
	}
}
