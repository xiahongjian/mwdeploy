package ws

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/gorilla/websocket"
)

const (
	writeWait  = 10 * time.Second
	pongWait   = 60 * time.Second
	pingPeriod = 15 * time.Second
)

// Hub 处理 WebSocket 连接。
type Hub struct {
	bus      *Bus
	upgrader websocket.Upgrader
}

// NewHub 创建连接管理器。
func NewHub(bus *Bus) *Hub {
	return &Hub{
		bus: bus,
		upgrader: websocket.Upgrader{
			ReadBufferSize:  4096,
			WriteBufferSize: 4096,
			CheckOrigin:     func(r *http.Request) bool { return true },
		},
	}
}

type clientMessage struct {
	Type   string  `json:"type"`
	HostID *uint64 `json:"hostId"`
}

// Handle 升级连接并推送事件。
func (h *Hub) Handle(w http.ResponseWriter, r *http.Request, taskID uint64) {
	afterSeq, _ := strconv.ParseInt(r.URL.Query().Get("afterSeq"), 10, 64)

	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	frames, cancel := h.bus.Subscribe(taskID)
	defer cancel()

	done := make(chan struct{})
	var hostFilter *uint64

	go func() {
		defer close(done)
		_ = conn.SetReadDeadline(time.Now().Add(pongWait))
		conn.SetPongHandler(func(string) error {
			return conn.SetReadDeadline(time.Now().Add(pongWait))
		})
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var msg clientMessage
			if err := json.Unmarshal(data, &msg); err != nil {
				continue
			}
			switch msg.Type {
			case "subscribe":
				hostFilter = msg.HostID
			case "ping":
				_ = conn.WriteControl(websocket.PongMessage, []byte("pong"), time.Now().Add(writeWait))
			}
		}
	}()

	ticker := time.NewTicker(pingPeriod)
	defer ticker.Stop()

	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			_ = conn.SetWriteDeadline(time.Now().Add(writeWait))
			heartbeat := Frame{
				V: 1, Type: "heartbeat", TaskID: taskID,
				TS:   time.Now().UTC(),
				Data: map[string]any{"serverTime": time.Now().UTC()},
			}
			if err := conn.WriteJSON(heartbeat); err != nil {
				return
			}
		case frame, ok := <-frames:
			if !ok {
				return
			}
			if frame.Seq != 0 && frame.Seq <= afterSeq {
				continue
			}
			if hostFilter != nil && !matchHost(frame, *hostFilter) {
				continue
			}
			_ = conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := conn.WriteJSON(frame); err != nil {
				return
			}
		}
	}
}

func matchHost(frame Frame, hostID uint64) bool {
	data, ok := frame.Data.(map[string]any)
	if !ok {
		return true
	}
	if v, ok := data["hostId"]; ok {
		switch val := v.(type) {
		case uint64:
			return val == hostID
		case int:
			return uint64(val) == hostID
		case float64:
			return uint64(val) == hostID
		}
	}
	return frame.Type != "log" && frame.Type != "step.status"
}
