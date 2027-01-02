package channelmember

import (
	"context"
	"maps"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// memberCache holds one member set per channel, so conversations.members is
// called per channel and not per ChannelMember.
type memberCache struct {
	ttl   time.Duration
	now   func() time.Time
	group singleflight.Group

	mu      sync.Mutex
	entries map[string]memberEntry
}

type memberEntry struct {
	members map[string]bool
	fetched time.Time
}

func newMemberCache(ttl time.Duration) *memberCache {
	return &memberCache{ttl: ttl, now: time.Now, entries: map[string]memberEntry{}}
}

// has reports whether user is in channel, reading the members with list when
// the set cached under key is missing or older than the TTL. Concurrent reads
// of one channel share a single list call.
func (c *memberCache) has(ctx context.Context, key, channel, user string, list func(context.Context, string) ([]string, error)) (bool, error) {
	if members, ok := c.fresh(key); ok {
		return members[user], nil
	}

	_, err, _ := c.group.Do(key, func() (any, error) {
		// Another caller may have filled it between our check and Do.
		if _, ok := c.fresh(key); ok {
			return nil, nil
		}
		ids, err := list(ctx, channel)
		if err != nil {
			return nil, err
		}
		set := make(map[string]bool, len(ids))
		for _, id := range ids {
			set[id] = true
		}
		c.mu.Lock()
		c.entries[key] = memberEntry{members: set, fetched: c.now()}
		c.mu.Unlock()
		return nil, nil
	})
	if err != nil {
		return false, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	return c.entries[key].members[user], nil
}

func (c *memberCache) fresh(key string) (map[string]bool, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	return e.members, ok && c.now().Sub(e.fetched) < c.ttl
}

// set records the provider's own invite (in=true) or kick (in=false), so the
// next Observe does not see stale state.
func (c *memberCache) set(key, user string, in bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok {
		return
	}
	// Copy on write: readers may hold the old map.
	members := maps.Clone(e.members)
	if in {
		members[user] = true
	} else {
		delete(members, user)
	}
	c.entries[key] = memberEntry{members: members, fetched: e.fetched}
}

// forget drops a channel, e.g. after channel_not_found.
func (c *memberCache) forget(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, key)
}

// userCache maps emails to user IDs. Expired entries are kept, so a lookup
// after the TTL can be told apart from the first lookup after a restart.
type userCache struct {
	ttl time.Duration
	now func() time.Time

	mu      sync.Mutex
	entries map[string]userEntry
}

type userEntry struct {
	id      string
	fetched time.Time
}

func newUserCache(ttl time.Duration) *userCache {
	return &userCache{ttl: ttl, now: time.Now, entries: map[string]userEntry{}}
}

// get returns the cached ID, whether it is fresh, and whether the email was
// seen at all since the process started.
func (c *userCache) get(email string) (id string, fresh, seen bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[email]
	if !ok {
		return "", false, false
	}
	return e.id, c.now().Sub(e.fetched) < c.ttl, true
}

func (c *userCache) put(email, id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[email] = userEntry{id: id, fetched: c.now()}
}
