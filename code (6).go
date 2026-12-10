package main

import (
	"encoding/json"
	"log"
	"math"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// Track は戦術ユニット（味方・敵・ジャミング源）を表す
type Track struct {
	ID          string      `json:"id"`
	Callsign    string      `json:"callsign"`
	SIDC        string      `json:"sidc"`        // MIL-STD-2525 コード
	Affiliation string      `json:"affiliation"` // FRIENDLY, HOSTILE, JAMMER
	Lat         float64     `json:"lat"`
	Lon         float64     `json:"lon"`
	Heading     float64     `json:"heading"`
	Speed       float64     `json:"speed"`        // m/s
	SensorRange float64     `json:"sensor_range"` // 索敵/妨害半径 (m)
	Jammed      bool        `json:"jammed"`       // 電子妨害下にあるか
	SignalQual  int         `json:"signal_qual"`  // 通信品質 (0-100%)
	History     [][]float64 `json:"history"`      // 航跡可視化用 [lon, lat]
}

// DataLinkEdge は可視化用の通信リンク（誰と誰がデータリンクで繋がっているか）
type DataLinkEdge struct {
	FromID  string `json:"from_id"`
	ToID    string `json:"to_id"`
	Quality int    `json:"quality"` // 0-100%
}

// TacticalFrame はJS/Swiftへ10Hzで配信される可視化フレーム全体
type TacticalFrame struct {
	Timestamp int64          `json:"timestamp"`
	Tracks    []Track        `json:"tracks"`
	Links     []DataLinkEdge `json:"links"`
}

// InboundMsg はJS/Swiftからのコマンド・偵察報告
type InboundMsg struct {
	Type    string          `json:"type"` // "COMMAND" or "SPOT_REPORT"
	Payload json.RawMessage `json:"payload"`
}

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

type Simulator struct {
	mu      sync.RWMutex
	tracks  map[string]*Track
	clients map[*websocket.Conn]bool
}

func NewSimulator() *Simulator {
	sim := &Simulator{
		tracks:  make(map[string]*Track),
		clients: make(map[*websocket.Conn]bool),
	}
	// 初期シナリオ配置（関西国際空港〜大阪湾周辺）
	sim.tracks["HQ-1"] = &Track{
		ID: "HQ-1", Callsign: "AWACS-OVERLORD", SIDC: "SFAPMF----",
		Affiliation: "FRIENDLY", Lat: 34.48, Lon: 135.20,
		Heading: 90, Speed: 180, SensorRange: 18000, SignalQual: 100,
	}
	sim.tracks["UAV-1"] = &Track{
		ID: "UAV-1", Callsign: "REAPER-01", SIDC: "SFAPMFQ---",
		Affiliation: "FRIENDLY", Lat: 34.40, Lon: 135.15,
		Heading: 45, Speed: 120, SensorRange: 10000, SignalQual: 100,
	}
	sim.tracks["EW-1"] = &Track{
		ID: "EW-1", Callsign: "RED-JAMMER", SIDC: "SHGPE-----",
		Affiliation: "JAMMER", Lat: 34.44, Lon: 135.32,
		Heading: 270, Speed: 30, SensorRange: 9000, SignalQual: 100,
	}
	return sim
}

// 2点間の距離(m)を簡易計算
func haversine(lat1, lon1, lat2, lon2 float64) float64 {
	const R = 6371000.0
	dLat := (lat2 - lat1) * math.Pi / 180.0
	dLon := (lon2 - lon1) * math.Pi / 180.0
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*math.Pi/180.0)*math.Cos(lat2*math.Pi/180.0)*
			math.Sin(dLon/2)*math.Sin(dLon/2)
	return R * 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}

func (s *Simulator) Step(dt float64) TacticalFrame {
	s.mu.Lock()
	defer s.mu.Unlock()

	var jammers []*Track
	var friendlies []*Track

	// 1. 移動演算と航跡記録
	for _, t := range s.tracks {
		if t.Speed > 0 {
			rad := t.Heading * math.Pi / 180.0
			dist := t.Speed * dt
			t.Lat += (dist * math.Cos(rad)) / 111320.0
			t.Lon += (dist * math.Sin(rad)) / (111320.0 * math.Cos(t.Lat*math.Pi/180.0))
		}
		// 航跡履歴を最新40点まで保持
		t.History = append(t.History, []float64{t.Lon, t.Lat})
		if len(t.History) > 40 {
			t.History = t.History[1:]
		}

		if t.Affiliation == "JAMMER" {
			jammers = append(jammers, t)
		} else if t.Affiliation == "FRIENDLY" {
			friendlies = append(friendlies, t)
		}
	}

	// 2. 電子妨害（EW）による通信劣化の計算
	for _, f := range friendlies {
		f.Jammed = false
		f.SignalQual = 100
		for _, j := range jammers {
			d := haversine(f.Lat, f.Lon, j.Lat, j.Lon)
			if d < j.SensorRange {
				f.Jammed = true
				// ジャマーに近いほど通信品質が低下
				qual := int((d / j.SensorRange) * 60)
				if qual < f.SignalQual {
					f.SignalQual = qual
				}
			}
		}
	}

	// 3. 味方機間のデータリンク網（トポロジー）構築
	var links []DataLinkEdge
	for i := 0; i < len(friendlies); i++ {
		for k := i + 1; k < len(friendlies); k++ {
			d := haversine(friendlies[i].Lat, friendlies[i].Lon, friendlies[k].Lat, friendlies[k].Lon)
			if d < 35000 { // 35km以内ならデータリンク接続
				minQual := friendlies[i].SignalQual
				if friendlies[k].SignalQual < minQual {
					minQual = friendlies[k].SignalQual
				}
				links = append(links, DataLinkEdge{
					FromID:  friendlies[i].ID,
					ToID:    friendlies[k].ID,
					Quality: minQual,
				})
			}
		}
	}

	snapshot := make([]Track, 0, len(s.tracks))
	for _, t := range s.tracks {
		snapshot = append(snapshot, *t)
	}

	return TacticalFrame{
		Timestamp: time.Now().UnixMilli(),
		Tracks:    snapshot,
		Links:     links,
	}
}

func (s *Simulator) Run() {
	ticker := time.NewTicker(100 * time.Millisecond) // 10Hz
	for range ticker.C {
		frame := s.Step(0.1)
		data, _ := json.Marshal(frame)

		s.mu.RLock()
		for client := range s.clients {
			if err := client.WriteMessage(websocket.TextMessage, data); err != nil {
				client.Close()
				delete(s.clients, client)
			}
		}
		s.mu.RUnlock()
	}
}

func (s *Simulator) HandleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	s.mu.Lock()
	s.clients[conn] = true
	s.mu.Unlock()

	for {
		_, msgBytes, err := conn.ReadMessage()
		if err != nil {
			s.mu.Lock()
			delete(s.clients, conn)
			s.mu.Unlock()
			break
		}
		var msg InboundMsg
		if json.Unmarshal(msgBytes, &msg) == nil {
			s.handleInbound(msg)
		}
	}
}

func (s *Simulator) handleInbound(msg InboundMsg) {
	s.mu.Lock()
	defer s.mu.Unlock()

	switch msg.Type {
	case "COMMAND":
		var cmd struct {
			TargetID string  `json:"target_id"`
			DestLat  float64 `json:"dest_lat"`
			DestLon  float64 `json:"dest_lon"`
		}
		if json.Unmarshal(msg.Payload, &cmd) == nil {
			if t, ok := s.tracks[cmd.TargetID]; ok {
				dLon := (cmd.DestLon - t.Lon) * math.Pi / 180.0
				lat1 := t.Lat * math.Pi / 180.0
				lat2 := cmd.DestLat * math.Pi / 180.0
				y := math.Sin(dLon) * math.Cos(lat2)
				x := math.Cos(lat1)*math.Sin(lat2) - math.Sin(lat1)*math.Cos(lat2)*math.Cos(dLon)
				t.Heading = math.Mod((math.Atan2(y, x)*180.0/math.Pi)+360.0, 360.0)
				t.Speed = 200.0
			}
		}
	case "SPOT_REPORT":
		var newTrack Track
		if json.Unmarshal(msg.Payload, &newTrack) == nil {
			newTrack.SignalQual = 100
			s.tracks[newTrack.ID] = &newTrack
		}
	}
}

func main() {
	sim := NewSimulator()
	go sim.Run()

	http.HandleFunc("/ws", sim.HandleWS)
	log.Println("C4I Tactical Core running on :8080")
	log.Fatal(http.ListenAndServe(":8080", nil))
}
