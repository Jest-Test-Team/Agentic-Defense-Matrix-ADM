package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/netip"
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

// sessionKey identifies a session by the id the client chose and the digest of
// the token it was issued. Clients that choose the same id get separate sessions.
type sessionKey struct {
	id     string
	digest [sha256.Size]byte
}

type sessionStore struct {
	mu       sync.Mutex
	sessions map[sessionKey]*Session
	now      func() time.Time
}

func newSessionStore() *sessionStore {
	return &sessionStore{sessions: make(map[sessionKey]*Session), now: time.Now}
}

// open continues the session that id and token name. Without a matching token it
// starts a new one and returns the token the caller needs to continue it. owner
// is the client the session is counted against when the store is full.
func (s *sessionStore) open(id, token, owner string) (*Session, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	if session, ok := s.sessions[sessionKey{id, sha256.Sum256([]byte(token))}]; ok && now.Sub(session.lastUsed) < sessionIdleTimeout {
		session.continued = true
		session.lastUsed = now
		session.Conversation.TruncateToLimit(maxSessionMessages)
		return session, "", nil
	}

	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, "", err
	}
	issued := hex.EncodeToString(secret)
	s.makeRoom(now, owner)
	session := &Session{
		ID:           id,
		AgentRole:    "planner",
		Conversation: ollama.NewConversation(),
		CreatedAt:    now,
		lastUsed:     now,
		owner:        owner,
	}
	s.sessions[sessionKey{id, sha256.Sum256([]byte(issued))}] = session
	return session, issued, nil
}

// makeRoom drops idle sessions and, if the store is still full, one session of
// the owner that holds the most, counting the session about to be added. A
// client that opens many sessions therefore displaces its own. Among those, a
// session never continued goes first, then the one unused for longest. The
// caller holds the lock.
func (s *sessionStore) makeRoom(now time.Time, newOwner string) {
	if len(s.sessions) < maxSessions {
		return
	}
	held := map[string]int{newOwner: 1}
	for key, session := range s.sessions {
		if now.Sub(session.lastUsed) >= sessionIdleTimeout {
			delete(s.sessions, key)
		} else {
			held[session.owner]++
		}
	}
	if len(s.sessions) < maxSessions {
		return
	}
	var victimKey sessionKey
	var victim *Session
	for key, session := range s.sessions {
		if victim == nil || evictBefore(session, victim, held) {
			victimKey, victim = key, session
		}
	}
	delete(s.sessions, victimKey)
}

// evictBefore reports whether a should be dropped in preference to b.
func evictBefore(a, b *Session, held map[string]int) bool {
	if held[a.owner] != held[b.owner] {
		return held[a.owner] > held[b.owner]
	}
	if a.continued != b.continued {
		return !a.continued
	}
	return a.lastUsed.Before(b.lastUsed)
}

// sessionOwner groups a client address for the limit above. An IPv6 client
// usually has a whole /64, so those addresses count as one.
func sessionOwner(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil || !addr.Is6() || addr.Is4In6() {
		return ip
	}
	prefix, err := addr.Prefix(64)
	if err != nil {
		return ip
	}
	return prefix.String()
}

func (s *sessionStore) remove(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key := range s.sessions {
		if key.id == id {
			delete(s.sessions, key)
		}
	}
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
