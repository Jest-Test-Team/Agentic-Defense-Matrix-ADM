package main

import "sync"

// maxAlerts is how many alerts are kept. The oldest is dropped first.
const maxAlerts = 1000

type alertStore struct {
	mu     sync.Mutex
	alerts []Alert
}

func (s *alertStore) add(alert Alert) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.alerts) >= maxAlerts {
		s.alerts = append(s.alerts[:0], s.alerts[len(s.alerts)-maxAlerts+1:]...)
	}
	s.alerts = append(s.alerts, alert)
}

// list returns the kept alerts, oldest first.
func (s *alertStore) list() []Alert {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Alert{}, s.alerts...)
}
