package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/adm/pkg/ringbuffer"
	"go.uber.org/zap"
)

// SIEMClient sends events to the SIEM in the background. A request never waits
// for the SIEM: when the queue is full the event is dropped.
type SIEMClient struct {
	baseURL string
	queue   chan ringbuffer.Event
	// key turns a client address into a reference, so the address is not sent.
	key    []byte
	http   *http.Client
	logger *zap.Logger
}

func NewSIEMClient(logger *zap.Logger) *SIEMClient {
	url := os.Getenv("ADM_SIEM_URL")
	if url == "" {
		url = "http://localhost:9091"
	}
	s := &SIEMClient{
		baseURL: url,
		queue:   make(chan ringbuffer.Event, 256),
		key:     make([]byte, 32),
		http:    &http.Client{Timeout: 2 * time.Second},
		logger:  logger,
	}
	_, _ = rand.Read(s.key) // never fails
	go s.run()
	return s
}

func (s *SIEMClient) run() {
	for event := range s.queue {
		if err := s.IngestEvent(event); err != nil {
			s.logger.Warn("event not delivered to the SIEM", zap.Error(err))
		}
	}
}

func (s *SIEMClient) IngestEvent(event ringbuffer.Event) error {
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	resp, err := s.http.Post(s.baseURL+"/api/v1/events", "application/json", bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("SIEM answered %d", resp.StatusCode)
	}
	return nil
}

// reportRefusal queues the event for a refused prompt. The prompt is not sent.
func (s *SIEMClient) reportRefusal(sessionID, owner string) {
	// The session ID comes from the client; send one the SIEM accepts.
	if len(sessionID) > maxSessionIDLength || strings.IndexFunc(sessionID, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		sessionID = "invalid-session-id"
	}
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(owner))
	now := time.Now()
	event := ringbuffer.Event{
		ID:        fmt.Sprintf("gateway-%d", now.UnixNano()),
		SessionID: sessionID,
		Source:    "gateway",
		EventType: "prompt_injection",
		Severity:  8,
		Timestamp: now,
		Labels:    map[string]string{"client": hex.EncodeToString(mac.Sum(nil)[:8])},
	}
	select {
	case s.queue <- event:
	default:
	}
}
