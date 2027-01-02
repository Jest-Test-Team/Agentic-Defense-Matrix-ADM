package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"sync"
	"time"

	"github.com/adm/pkg/ollama"
)

// Limits keep the in-memory session store small enough for a 1 GB host.
const (
	maxSessions        = 500
	sessionIdleTimeout = 30 * time.Minute
	maxSessionMessages = 20
	maxSessionIDLength = 128

	// sessionTokenHeader carries the secret issued with a new session. Only its
	// holder can continue that session: the session id alone is not enough.
	sessionTokenHeader = "X-Session-Token"
)

var errSessionNotYours = errors.New("session exists and " + sessionTokenHeader + " does not match")

type sessionStore struct {
	mu       sync.Mutex
	sessions map[string]*Session
	now      func() time.Time
}

func newSessionStore() *sessionStore {
	return &sessionStore{sessions: make(map[string]*Session), now: time.Now}
}

// open returns the session for id. For a new session it also returns the token
// that the caller has to send to continue it.
func (s *sessionStore) open(id, token string) (*Session, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	if session, ok := s.sessions[id]; ok && now.Sub(session.lastUsed) < sessionIdleTimeout {
		presented := sha256.Sum256([]byte(token))
		if subtle.ConstantTimeCompare(presented[:], session.key[:]) != 1 {
			return nil, "", errSessionNotYours
		}
		session.lastUsed = now
		session.Conversation.TruncateToLimit(maxSessionMessages)
		return session, "", nil
	}

	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, "", err
	}
	issued := hex.EncodeToString(secret)
	s.makeRoom(now)
	session := &Session{
		ID:           id,
		AgentRole:    "planner",
		Conversation: ollama.NewConversation(),
		CreatedAt:    now,
		lastUsed:     now,
		key:          sha256.Sum256([]byte(issued)),
	}
	s.sessions[id] = session
	return session, issued, nil
}

// makeRoom drops idle sessions and, if the store is still full, the one unused
// for longest. The caller holds the lock.
func (s *sessionStore) makeRoom(now time.Time) {
	if len(s.sessions) < maxSessions {
		return
	}
	oldestID, oldest := "", now
	for id, session := range s.sessions {
		if now.Sub(session.lastUsed) >= sessionIdleTimeout {
			delete(s.sessions, id)
		} else if !session.lastUsed.After(oldest) {
			oldestID, oldest = id, session.lastUsed
		}
	}
	if len(s.sessions) >= maxSessions {
		delete(s.sessions, oldestID)
	}
}

func (s *sessionStore) remove(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, id)
}

func (s *sessionStore) list() []*Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Session, 0, len(s.sessions))
	for _, session := range s.sessions {
		out = append(out, session)
	}
	return out
}

func (s *sessionStore) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.sessions)
}
