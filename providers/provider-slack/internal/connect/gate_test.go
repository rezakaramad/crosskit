package connect

import (
	"errors"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"

	"github.com/rezakaramad/crosskit/providers/provider-slack/apis/v1alpha1"
	"github.com/rezakaramad/crosskit/providers/provider-slack/internal/slack"
)

func TestGate(t *testing.T) {
	permanent := &slack.Error{Method: "conversations.create", Code: "name_taken", Reason: slack.ReasonNameTakenByOther, Kind: slack.KindPermanent}
	temporary := &slack.Error{Method: "conversations.info", Code: "internal_error", Reason: slack.ReasonSlackError, Kind: slack.KindTemporary}

	now := time.Unix(1_700_000_000, 0)
	newGate := func() *Gate {
		g := NewGate(10 * time.Minute)
		g.now = func() time.Time { return now }
		return g
	}
	newCR := func() *v1alpha1.Channel {
		return &v1alpha1.Channel{UID: "uid-1", Generation: 1}
	}

	cases := map[string]struct {
		err    error
		change func(*v1alpha1.Channel)
		after  time.Duration
		held   bool
	}{
		"PermanentIsHeld":      {err: permanent, held: true},
		"TemporaryIsNotHeld":   {err: temporary},
		"ReleasedAfterPoll":    {err: permanent, after: 10 * time.Minute},
		"ReleasedOnSpecChange": {err: permanent, change: func(c *v1alpha1.Channel) { c.SetGeneration(2) }},
		"ReleasedOnExternalName": {err: permanent, change: func(c *v1alpha1.Channel) {
			meta.SetExternalName(c, "C123")
		}},
		"ReleasedOnDeletion": {err: permanent, change: func(c *v1alpha1.Channel) {
			c.SetDeletionTimestamp(&metav1.Time{Time: now})
		}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			g, cr := newGate(), newCR()
			_ = g.Record(cr, tc.err)
			if tc.change != nil {
				tc.change(cr)
			}
			now = now.Add(tc.after)

			err := g.Check(cr)
			if held := err != nil; held != tc.held {
				t.Fatalf("want held=%v, got %v", tc.held, err)
			}
			if tc.held && !errors.Is(err, tc.err) {
				t.Errorf("want the remembered error, got %v", err)
			}
		})
	}

	t.Run("SuccessForgets", func(t *testing.T) {
		g, cr := newGate(), newCR()
		_ = g.Record(cr, permanent)
		_ = g.Record(cr, nil)
		if err := g.Check(cr); err != nil {
			t.Errorf("want nothing held after success, got %v", err)
		}
	})
}
