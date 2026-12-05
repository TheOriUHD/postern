package mail

import (
	"container/list"
	"sync"
	"time"
)

// bodyCache keeps what serving a message body costs most to rebuild: the
// sanitized body and, briefly, the decrypted source its attachments are cut
// from. It is small and short-lived on purpose (the same engine runs in the
// phone app, and plaintext mail should not sit in memory): a byte budget,
// least recently used out first, entries expire.
type bodyCache struct {
	mu      sync.Mutex
	entries map[string]*list.Element
	order   *list.List // front = most recently used
	bytes   int
	now     func() time.Time
}

const (
	bodyCacheBytes = 24 << 20
	bodyCacheItem  = 8 << 20 // larger values are not kept
	bodyCacheTTL   = 2 * time.Minute
)

type bodyCacheEntry struct {
	key, owner string
	value      any
	size       int
	expires    time.Time
}

func newBodyCache() *bodyCache {
	return &bodyCache{entries: map[string]*list.Element{}, order: list.New(), now: time.Now}
}

func (c *bodyCache) get(key string) (any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el := c.entries[key]
	if el == nil {
		return nil, false
	}
	e := el.Value.(*bodyCacheEntry)
	if c.now().After(e.expires) {
		c.remove(el)
		return nil, false
	}
	c.order.MoveToFront(el)
	return e.value, true
}

// put stores value for key; userID and msgID say whose message it belongs to
// (dropMessage).
func (c *bodyCache) put(key, userID, msgID string, value any, size int) {
	if size > bodyCacheItem {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el := c.entries[key]; el != nil {
		c.remove(el)
	}
	e := &bodyCacheEntry{key: key, owner: userID + "\x00" + msgID, value: value, size: size, expires: c.now().Add(bodyCacheTTL)}
	c.entries[key] = c.order.PushFront(e)
	c.bytes += size
	for c.bytes > bodyCacheBytes {
		c.remove(c.order.Back())
	}
}

// dropMessage forgets everything cached for a message (its body was stored
// again or it was deleted).
func (c *bodyCache) dropMessage(userID, msgID string) {
	owner := userID + "\x00" + msgID
	c.mu.Lock()
	defer c.mu.Unlock()
	for el := c.order.Front(); el != nil; {
		next := el.Next()
		if el.Value.(*bodyCacheEntry).owner == owner {
			c.remove(el)
		}
		el = next
	}
}

func (c *bodyCache) remove(el *list.Element) {
	e := el.Value.(*bodyCacheEntry)
	c.order.Remove(el)
	delete(c.entries, e.key)
	c.bytes -= e.size
}
