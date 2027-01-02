package main

import (
	"errors"
	"regexp"
	"unicode"
	"unicode/utf8"

	"github.com/adm/pkg/ringbuffer"
)

// Limits on the fields of one event.
const (
	maxIDLength     = 128
	maxSourceLength = 64
	maxLabels       = 16
	maxKeyLength    = 64
	maxValueLength  = 256
	maxPayload      = 4096
	maxSeverity     = 10
	maxStoredEvents = 10_000
)

var eventType = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)

// validName reports whether s is short printable text.
func validName(s string, limit int) bool {
	if s == "" || len(s) > limit || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

func validateEvent(event *ringbuffer.Event) error {
	switch {
	case !eventType.MatchString(event.EventType):
		return errors.New("EventType is missing or invalid")
	case !validName(event.SessionID, maxIDLength):
		return errors.New("SessionID is missing or invalid")
	case event.ID != "" && !validName(event.ID, maxIDLength):
		return errors.New("ID is invalid")
	case event.Source != "" && !validName(event.Source, maxSourceLength):
		return errors.New("Source is invalid")
	case event.Severity < 0 || event.Severity > maxSeverity:
		return errors.New("Severity is out of range")
	case len(event.Labels) > maxLabels:
		return errors.New("too many labels")
	case len(event.Payload) > maxPayload:
		return errors.New("Payload is too large")
	}
	for key, value := range event.Labels {
		if !validName(key, maxKeyLength) || len(value) > maxValueLength {
			return errors.New("a label is invalid")
		}
	}
	return nil
}
