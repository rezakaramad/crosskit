package connect

import (
	"sync"
	"time"

	"k8s.io/apimachinery/pkg/types"

	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"

	"github.com/rezakaramad/crosskit/providers/provider-slack/internal/slack"
)

// A Gate remembers permanent Slack errors per managed resource, so the same
// failure is not retried against Slack faster than the poll interval. It
// opens early when the resource's spec or external-name changes.
type Gate struct {
	interval time.Duration
	now      func() time.Time

	mu      sync.Mutex
	entries map[types.UID]gateEntry
}

type gateEntry struct {
	generation   int64
	externalName string
	deleting     bool
	err          error
	until        time.Time
}

// NewGate returns a Gate that holds errors for interval.
func NewGate(interval time.Duration) *Gate {
	return &Gate{interval: interval, now: time.Now, entries: map[types.UID]gateEntry{}}
}

// Check returns the remembered error if mg has not changed since it failed
// and the interval has not passed.
func (g *Gate) Check(mg resource.Managed) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	e, ok := g.entries[mg.GetUID()]
	if !ok {
		return nil
	}
	cur := g.entryFor(mg, gateEntry{})
	changed := cur.generation != e.generation || cur.externalName != e.externalName || cur.deleting != e.deleting
	if changed || !g.now().Before(e.until) {
		delete(g.entries, mg.GetUID())
		return nil
	}
	return e.err
}

// Record remembers err if it is permanent or a configuration error, forgets
// mg on success, and returns err unchanged.
func (g *Gate) Record(mg resource.Managed, err error) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	switch {
	case err == nil:
		delete(g.entries, mg.GetUID())
	case slack.KindOf(err) == slack.KindPermanent || slack.KindOf(err) == slack.KindConfig:
		g.entries[mg.GetUID()] = g.entryFor(mg, gateEntry{err: err, until: g.now().Add(g.interval)})
	}
	return err
}

// entryFor fills the identity fields of e from mg's current state.
func (g *Gate) entryFor(mg resource.Managed, e gateEntry) gateEntry {
	e.generation = mg.GetGeneration()
	e.externalName = meta.GetExternalName(mg)
	e.deleting = meta.WasDeleted(mg)
	return e
}
