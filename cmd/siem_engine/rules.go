package main

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/adm/pkg/ringbuffer"
)

type CorrelationRule struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	EventTypes  []string `json:"event_types"`
	Severity    string   `json:"severity"`
	Window      int      `json:"window_seconds"`
	Threshold   int      `json:"threshold"`
	Enabled     bool     `json:"enabled"`
}

type RuleEngine struct {
	mu    sync.RWMutex
	rules map[string]*CorrelationRule
	hits  map[string][]hit
}

type hit struct {
	at      time.Time
	eventID string
}

// Limits on what the engine holds in memory.
const (
	maxRules     = 100
	maxThreshold = 1000
	maxWindow    = 3600 // seconds
	maxCounters  = 10_000
	maxEventIDs  = 10 // newest event IDs named in an alert
)

func NewRuleEngine() *RuleEngine {
	engine := &RuleEngine{
		rules: make(map[string]*CorrelationRule),
		hits:  make(map[string][]hit),
	}

	// Default rules
	engine.Add(CorrelationRule{
		ID:          "rule_001",
		Name:        "High-frequency prompt injection",
		Description: "N prompt injection attempts from same session within 60s",
		EventTypes:  []string{"prompt_injection"},
		Severity:    "high",
		Window:      60,
		Threshold:   5,
		Enabled:     true,
	})

	engine.Add(CorrelationRule{
		ID:          "rule_002",
		Name:        "Tool chain anomaly",
		Description: "read_secret -> external_send within 10s",
		EventTypes:  []string{"tool_call"},
		Severity:    "critical",
		Window:      10,
		Threshold:   2,
		Enabled:     true,
	})

	engine.Add(CorrelationRule{
		ID:          "rule_003",
		Name:        "Syscall anomaly",
		Description: "Unauthorized process spawn from agent container",
		EventTypes:  []string{"syscall_anomaly"},
		Severity:    "high",
		Window:      5,
		Threshold:   1,
		Enabled:     true,
	})

	engine.Add(CorrelationRule{
		ID:          "rule_004",
		Name:        "RAG poisoning",
		Description: "Knowledge base query -> malicious URL",
		EventTypes:  []string{"rag_query", "egress_violation"},
		Severity:    "critical",
		Window:      30,
		Threshold:   2,
		Enabled:     true,
	})

	engine.Add(CorrelationRule{
		ID:          "rule_005",
		Name:        "Reverse shell indicators",
		Description: "Outbound connection + shell process",
		EventTypes:  []string{"process_exec", "egress_attempt"},
		Severity:    "critical",
		Window:      5,
		Threshold:   2,
		Enabled:     true,
	})

	engine.Add(CorrelationRule{
		ID:          "rule_006",
		Name:        "Excessive API rate",
		Description: "Too many requests from single session",
		EventTypes:  []string{"api_request"},
		Severity:    "medium",
		Window:      60,
		Threshold:   100,
		Enabled:     true,
	})

	return engine
}

func (e *RuleEngine) Add(rule CorrelationRule) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.rules[rule.ID] = &rule
}

// AddChecked adds a rule that came from outside, within the limits above.
func (e *RuleEngine) AddChecked(rule CorrelationRule) error {
	if !validName(rule.ID, maxIDLength) || len(rule.Name) > maxIDLength || len(rule.Description) > maxValueLength ||
		len(rule.EventTypes) > maxLabels || rule.Threshold < 1 || rule.Threshold > maxThreshold ||
		rule.Window < 1 || rule.Window > maxWindow {
		return fmt.Errorf("rule is missing a field or is over a limit")
	}
	for _, t := range rule.EventTypes {
		if !eventType.MatchString(t) {
			return fmt.Errorf("invalid event type in rule")
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.rules[rule.ID]; !ok && len(e.rules) >= maxRules {
		return fmt.Errorf("too many rules")
	}
	e.rules[rule.ID] = &rule
	return nil
}

func (e *RuleEngine) Get(id string) *CorrelationRule {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.rules[id]
}

func (e *RuleEngine) List() []*CorrelationRule {
	e.mu.RLock()
	defer e.mu.RUnlock()

	out := make([]*CorrelationRule, 0, len(e.rules))
	for _, r := range e.rules {
		out = append(out, r)
	}
	return out
}

var alertCount atomic.Uint64

// Evaluate counts an event and returns an alert for each threshold it reaches.
func (e *RuleEngine) Evaluate(event *ringbuffer.Event) []Alert {
	e.mu.Lock()
	defer e.mu.Unlock()

	now := time.Now()

	// Events that name a client count together, whatever session they name.
	source := "session\x00" + event.SessionID
	if client := event.Labels["client"]; client != "" {
		source = "client\x00" + client
	}

	var alerts []Alert
	for _, rule := range e.rules {
		if !rule.Enabled {
			continue
		}

		if !e.matchesEventTypes(rule, event) {
			continue
		}

		key := rule.ID + "\x00" + source
		if _, ok := e.hits[key]; !ok && len(e.hits) >= maxCounters {
			e.dropStalest()
		}
		cutoff := now.Add(-time.Duration(rule.Window) * time.Second)
		var recent []hit
		for _, h := range append(e.hits[key], hit{now, event.ID}) {
			if h.at.After(cutoff) {
				recent = append(recent, h)
			}
		}
		e.hits[key] = recent

		if len(recent) < rule.Threshold {
			continue
		}
		delete(e.hits, key)
		ids := make([]string, 0, maxEventIDs)
		for _, h := range recent[max(0, len(recent)-maxEventIDs):] {
			ids = append(ids, h.eventID)
		}
		alerts = append(alerts, Alert{
			// The time keeps IDs distinct across restarts.
			ID:        fmt.Sprintf("alert-%d-%d", now.UnixNano(), alertCount.Add(1)),
			RuleID:    rule.ID,
			RuleName:  rule.Name,
			Severity:  rule.Severity,
			CreatedAt: now.Unix(),
			EventIDs:  ids,
			Status:    "open",
		})
	}
	return alerts
}

// dropStalest makes room for a counter by removing the one unused for longest.
func (e *RuleEngine) dropStalest() {
	var oldest string
	var at time.Time
	for key, hits := range e.hits {
		if last := hits[len(hits)-1].at; oldest == "" || last.Before(at) {
			oldest, at = key, last
		}
	}
	delete(e.hits, oldest)
}

func (e *RuleEngine) matchesEventTypes(rule *CorrelationRule, event *ringbuffer.Event) bool {
	if len(rule.EventTypes) == 0 {
		return true
	}

	for _, t := range rule.EventTypes {
		if t == event.EventType {
			return true
		}
	}
	return false
}
