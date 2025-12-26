package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	agonessdk "agones.dev/agones/sdks/go"
	"github.com/pion/webrtc/v4"
)

//go:embed static
var staticFiles embed.FS

const (
	webrtcPort = 7000
	httpPort   = 9000
)

func main() {
	_, externalIP, externalPort, err := initAgones()
	if err != nil {
		log.Fatalf("Failed to initialize Agones: %v", err)
	}
	log.Printf("Got external address from Agones: %s:%d", externalIP, externalPort)

	// Create UDP listener on container port
	udpConn, err := net.ListenUDP("udp4", &net.UDPAddr{Port: webrtcPort})
	if err != nil {
		log.Fatalf("Failed to listen on UDP port %d: %v", webrtcPort, err)
	}
	defer udpConn.Close()
	log.Printf("Listening on UDP port %d (for WebRTC)", webrtcPort)

	// Create UDPMux with external address wrapper
	innerMux := webrtc.NewICEUDPMux(nil, udpConn)
	agonesUDPMux := NewAgonesUDPMux(innerMux, externalIP, externalPort)

	// Configure SettingEngine for ICE Lite
	settingEngine := webrtc.SettingEngine{}
	settingEngine.SetLite(true)
	settingEngine.SetICEUDPMux(agonesUDPMux)

	// Create API with custom settings
	api := webrtc.NewAPI(webrtc.WithSettingEngine(settingEngine))

	// Start HTTP server
	staticFS, _ := fs.Sub(staticFiles, "static")
	http.Handle("/", http.FileServer(http.FS(staticFS)))
	http.HandleFunc("/offer", handleOffer(api))

	go func() {
		addr := fmt.Sprintf(":%d", httpPort)
		log.Printf("Starting HTTP server on %s", addr)
		if err := http.ListenAndServe(addr, nil); err != nil {
			log.Fatalf("HTTP server failed: %v", err)
		}
	}()

	// Keep running until interrupted
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh
	log.Println("Shutting down...")
}

func handleOffer(api *webrtc.API) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "Failed to read body", http.StatusBadRequest)
			return
		}

		var offer webrtc.SessionDescription
		if err := json.Unmarshal(body, &offer); err != nil {
			http.Error(w, "Invalid JSON", http.StatusBadRequest)
			return
		}

		peerConnection, err := api.NewPeerConnection(webrtc.Configuration{})
		if err != nil {
			http.Error(w, "Failed to create PeerConnection", http.StatusInternalServerError)
			return
		}

		peerConnection.OnDataChannel(func(dc *webrtc.DataChannel) {
			log.Printf("DataChannel opened: %s", dc.Label())
			dc.OnMessage(func(msg webrtc.DataChannelMessage) {
				log.Printf("Received: %s", string(msg.Data))
				response := fmt.Sprintf("Server received: %s", string(msg.Data))
				if err := dc.SendText(response); err != nil {
					log.Printf("Failed to send response: %v", err)
				}
			})
		})

		peerConnection.OnICEConnectionStateChange(func(state webrtc.ICEConnectionState) {
			log.Printf("ICE Connection State: %s", state.String())
		})

		if err := peerConnection.SetRemoteDescription(offer); err != nil {
			http.Error(w, "Failed to set remote description", http.StatusInternalServerError)
			return
		}

		answer, err := peerConnection.CreateAnswer(nil)
		if err != nil {
			http.Error(w, "Failed to create answer", http.StatusInternalServerError)
			return
		}

		if err := peerConnection.SetLocalDescription(answer); err != nil {
			http.Error(w, "Failed to set local description", http.StatusInternalServerError)
			return
		}

		gatherComplete := webrtc.GatheringCompletePromise(peerConnection)
		<-gatherComplete

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(peerConnection.LocalDescription())
	}
}

func initAgones() (*agonessdk.SDK, string, int, error) {
	s, err := agonessdk.NewSDK()
	if err != nil {
		return nil, "", 0, fmt.Errorf("failed to create Agones SDK: %w", err)
	}

	if err := s.Ready(); err != nil {
		return nil, "", 0, fmt.Errorf("failed to mark as ready: %w", err)
	}

	// Start health check goroutine
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			if err := s.Health(); err != nil {
				log.Printf("Health check failed: %v", err)
			}
		}
	}()

	// Wait for GameServer to have address
	var externalIP string
	var externalPort int
	for i := 0; i < 30; i++ {
		gs, err := s.GameServer()
		if err != nil {
			return nil, "", 0, fmt.Errorf("failed to get GameServer: %w", err)
		}

		if gs.Status.Address != "" {
			externalIP = gs.Status.Address
			for _, p := range gs.Status.Ports {
				if p.Name == "webrtc" {
					externalPort = int(p.Port)
					break
				}
			}
			if externalPort != 0 {
				break
			}
		}

		log.Printf("Waiting for GameServer address... (attempt %d/30)", i+1)
		time.Sleep(1 * time.Second)
	}

	if externalIP == "" {
		return nil, "", 0, fmt.Errorf("GameServer address is empty after timeout")
	}
	if externalPort == 0 {
		return nil, "", 0, fmt.Errorf("failed to find webrtc port in GameServer status")
	}

	return s, externalIP, externalPort, nil
}
