// Package slack wraps the Slack Web API calls provider-slack makes, with one
// rate limiter per method and per-method error mapping.
package slack

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	slackapi "github.com/slack-go/slack"
)

// Slack Web API methods.
const (
	methodAuthTest    = "auth.test"
	methodList        = "conversations.list"
	methodInfo        = "conversations.info"
	methodCreate      = "conversations.create"
	methodArchive     = "conversations.archive"
	methodUnarchive   = "conversations.unarchive"
	methodRename      = "conversations.rename"
	methodSetTopic    = "conversations.setTopic"
	methodSetPurpose  = "conversations.setPurpose"
	methodInvite      = "conversations.invite"
	methodKick        = "conversations.kick"
	methodMembers     = "conversations.members"
	methodLookup      = "users.lookupByEmail"
	methodAdminDelete = "admin.conversations.delete"
	methodOAuthAccess = "oauth.v2.access"
)

const (
	// DefaultAPIURL is the Slack Web API base URL.
	DefaultAPIURL = "https://slack.com/api/"

	listPageSize    = 200
	membersPageSize = 1000
	httpTimeout     = 30 * time.Second
)

// Config of a Client.
type Config struct {
	// APIURL is the Web API base URL, with a trailing slash. Defaults to DefaultAPIURL.
	APIURL string
	// Token is the provisioning bot token.
	Token string
	// AdminToken is the optional org-level user token for admin.conversations.delete.
	AdminToken string
	// Limiters are shared by all clients of the process.
	Limiters *Limiters
	// HTTPClient defaults to a client with a 30s timeout.
	HTTPClient *http.Client
}

// A Client calls the Slack Web API. Errors are *Error values for Slack
// errors; codes that mean "done" for a method return nil.
type Client struct {
	bot      *slackapi.Client
	admin    *slackapi.Client
	limiters *Limiters
}

// New returns a Client.
func New(cfg Config) *Client {
	cfg = withDefaults(cfg)
	opts := []slackapi.Option{slackapi.OptionAPIURL(cfg.APIURL), slackapi.OptionHTTPClient(cfg.HTTPClient)}

	c := &Client{bot: slackapi.New(cfg.Token, opts...), limiters: cfg.Limiters}
	if cfg.AdminToken != "" {
		c.admin = slackapi.New(cfg.AdminToken, opts...)
	}
	return c
}

func withDefaults(cfg Config) Config {
	if cfg.APIURL == "" {
		cfg.APIURL = DefaultAPIURL
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: httpTimeout}
	}
	return cfg
}

// A Token is the result of a token refresh.
type Token struct {
	AccessToken  string
	RefreshToken string
	ExpiresIn    time.Duration
}

// RefreshToken exchanges a refresh token with oauth.v2.access. Never retry
// it for one refresh: Slack revokes the used refresh token. cfg.Token and
// cfg.AdminToken are not used.
func RefreshToken(ctx context.Context, cfg Config, clientID, clientSecret, refreshToken string) (Token, error) {
	cfg = withDefaults(cfg)
	c := &Client{limiters: cfg.Limiters}
	var r *slackapi.OAuthV2Response
	err := c.call(ctx, methodOAuthAccess, func() (err error) {
		r, err = slackapi.RefreshOAuthV2TokenContext(ctx, cfg.HTTPClient, clientID, clientSecret, refreshToken, slackapi.OAuthOptionAPIURL(cfg.APIURL))
		return err
	})
	if err != nil {
		return Token{}, err
	}
	if r.AccessToken == "" || r.RefreshToken == "" || r.ExpiresIn <= 0 {
		return Token{}, fmt.Errorf("slack %s: response has no rotating token; is token rotation enabled on the app?", methodOAuthAccess)
	}
	return Token{AccessToken: r.AccessToken, RefreshToken: r.RefreshToken, ExpiresIn: time.Duration(r.ExpiresIn) * time.Second}, nil
}

// Identity of the token's bot user, from auth.test.
type Identity struct {
	UserID string
	TeamID string
	// EnterpriseID is empty outside an Enterprise Grid org.
	EnterpriseID string
}

// A Channel as seen by the bot.
type Channel struct {
	ID         string
	Name       string
	IsPrivate  bool
	IsArchived bool
	// IsMember is whether the bot is in the channel.
	IsMember bool
	Topic    string
	Purpose  string
	Creator  string
}

func toChannel(ch *slackapi.Channel) Channel {
	return Channel{
		ID:         ch.ID,
		Name:       ch.Name,
		IsPrivate:  ch.IsPrivate,
		IsArchived: ch.IsArchived,
		IsMember:   ch.IsMember,
		Topic:      unescape(ch.Topic.Value),
		Purpose:    unescape(ch.Purpose.Value),
		Creator:    ch.Creator,
	}
}

// unescape reverts Slack's escaping of &, < and > in text fields, so a
// topic with "&" does not look like drift.
func unescape(s string) string {
	return strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&").Replace(s)
}

// AuthTest returns the identity of the bot token.
func (c *Client) AuthTest(ctx context.Context) (Identity, error) {
	var r *slackapi.AuthTestResponse
	err := c.call(ctx, methodAuthTest, func() (err error) {
		r, err = c.bot.AuthTestContext(ctx)
		return err
	})
	if err != nil {
		return Identity{}, err
	}
	return Identity{UserID: r.UserID, TeamID: r.TeamID, EnterpriseID: r.EnterpriseID}, nil
}

// FindChannelByName pages through all public and private channels, archived
// included, for one named name and created by creator.
func (c *Client) FindChannelByName(ctx context.Context, name, creator string) (Channel, bool, error) {
	params := &slackapi.GetConversationsParameters{
		Types:           []string{"public_channel", "private_channel"},
		ExcludeArchived: false,
		Limit:           listPageSize,
	}
	for {
		var page []slackapi.Channel
		var next string
		err := c.call(ctx, methodList, func() (err error) {
			page, next, err = c.bot.GetConversationsContext(ctx, params)
			return err
		})
		if err != nil {
			return Channel{}, false, err
		}
		for i := range page {
			if page[i].Name == name && page[i].Creator == creator {
				return toChannel(&page[i]), true, nil
			}
		}
		// Filters run after paging, so a page can be short or empty while more follow.
		if next == "" {
			return Channel{}, false, nil
		}
		params.Cursor = next
	}
}

// GetChannel returns a channel by ID. An unknown channel, or a private
// channel the bot is not in, is an error with ReasonChannelNotFound.
func (c *Client) GetChannel(ctx context.Context, id string) (Channel, error) {
	var ch *slackapi.Channel
	err := c.call(ctx, methodInfo, func() (err error) {
		ch, err = c.bot.GetConversationInfoContext(ctx, &slackapi.GetConversationInfoInput{ChannelID: id})
		return err
	})
	if err != nil {
		return Channel{}, err
	}
	return toChannel(ch), nil
}

// CreateChannel creates a public or private channel.
func (c *Client) CreateChannel(ctx context.Context, name string, private bool) (Channel, error) {
	var ch *slackapi.Channel
	err := c.call(ctx, methodCreate, func() (err error) {
		ch, err = c.bot.CreateConversationContext(ctx, slackapi.CreateConversationParams{ChannelName: name, IsPrivate: private})
		return err
	})
	if err != nil {
		return Channel{}, err
	}
	return toChannel(ch), nil
}

// UnarchiveChannel unarchives a channel; an active channel is fine.
func (c *Client) UnarchiveChannel(ctx context.Context, id string) error {
	return c.call(ctx, methodUnarchive, func() error {
		return c.bot.UnArchiveConversationContext(ctx, id)
	})
}

// RenameChannel renames a channel.
func (c *Client) RenameChannel(ctx context.Context, id, name string) error {
	return c.call(ctx, methodRename, func() error {
		_, err := c.bot.RenameConversationContext(ctx, id, name)
		return err
	})
}

// SetTopic sets a channel's topic; "" clears it.
func (c *Client) SetTopic(ctx context.Context, id, topic string) error {
	return c.call(ctx, methodSetTopic, func() error {
		_, err := c.bot.SetTopicOfConversationContext(ctx, id, topic)
		return err
	})
}

// SetPurpose sets a channel's purpose; "" clears it.
func (c *Client) SetPurpose(ctx context.Context, id, purpose string) error {
	return c.call(ctx, methodSetPurpose, func() error {
		_, err := c.bot.SetPurposeOfConversationContext(ctx, id, purpose)
		return err
	})
}

// ArchiveChannel archives a channel; an archived or missing channel is fine.
func (c *Client) ArchiveChannel(ctx context.Context, id string) error {
	return c.call(ctx, methodArchive, func() error {
		return c.bot.ArchiveConversationContext(ctx, id)
	})
}

// HasAdminToken reports whether DeleteChannel can be called.
func (c *Client) HasAdminToken() bool {
	return c.admin != nil
}

// DeleteChannel permanently deletes a channel with the admin token
// (Enterprise Grid only); a missing channel is fine.
func (c *Client) DeleteChannel(ctx context.Context, id string) error {
	if c.admin == nil {
		return &Error{Method: methodAdminDelete, Code: "no_admin_token", Reason: ReasonDeleteNotSupported, Kind: KindPermanent}
	}
	return c.call(ctx, methodAdminDelete, func() error {
		return c.admin.AdminConversationsDelete(ctx, id)
	})
}

// InviteUser invites one user; a user already in the channel is fine.
func (c *Client) InviteUser(ctx context.Context, channelID, userID string) error {
	return c.call(ctx, methodInvite, func() error {
		_, err := c.bot.InviteUsersToConversationContext(ctx, channelID, userID)
		return err
	})
}

// KickUser removes one user; a user not in the channel, or a missing channel, is fine.
func (c *Client) KickUser(ctx context.Context, channelID, userID string) error {
	return c.call(ctx, methodKick, func() error {
		return c.bot.KickUserFromConversationContext(ctx, channelID, userID)
	})
}

// ListMembers returns the user IDs in a channel. It fails if any page fails,
// never returning a partial list.
func (c *Client) ListMembers(ctx context.Context, channelID string) ([]string, error) {
	params := &slackapi.GetUsersInConversationParameters{ChannelID: channelID, Limit: membersPageSize}
	var members []string
	for {
		var page []string
		var next string
		err := c.call(ctx, methodMembers, func() (err error) {
			page, next, err = c.bot.GetUsersInConversationContext(ctx, params)
			return err
		})
		if err != nil {
			return nil, err
		}
		members = append(members, page...)
		if next == "" {
			return members, nil
		}
		params.Cursor = next
	}
}

// LookupUserByEmail returns the ID of the active user with this email.
// Unknown and deactivated users are an error with ReasonUserNotFound.
func (c *Client) LookupUserByEmail(ctx context.Context, email string) (string, error) {
	var u *slackapi.User
	err := c.call(ctx, methodLookup, func() (err error) {
		u, err = c.bot.GetUserByEmailContext(ctx, email)
		return err
	})
	if err != nil {
		return "", err
	}
	return u.ID, nil
}

// call runs fn behind method's rate limiter and maps its error.
func (c *Client) call(ctx context.Context, method string, fn func() error) error {
	if err := c.limiters.wait(ctx, method); err != nil {
		return err
	}
	return c.mapError(method, fn())
}

func (c *Client) mapError(method string, err error) error {
	if err == nil {
		return nil
	}

	if rl, ok := errors.AsType[*slackapi.RateLimitedError](err); ok {
		c.limiters.pause(method, rl.RetryAfter)
		return rateLimited(method, rl.RetryAfter)
	}

	if sc, ok := errors.AsType[slackapi.StatusCodeError](err); ok && sc.Code == http.StatusTooManyRequests {
		c.limiters.pause(method, defaultRateLimitPause)
		return rateLimited(method, defaultRateLimitPause)
	}

	se, ok := errors.AsType[slackapi.SlackErrorResponse](err)
	if !ok {
		// Transport, HTTP status and decode errors; the token is sent in the body, never in these.
		return fmt.Errorf("slack %s: %w", method, err)
	}

	o := classify(method, se.Err)
	if o.success {
		return nil
	}
	if o.reason == ReasonRateLimited {
		c.limiters.pause(method, defaultRateLimitPause)
		return rateLimited(method, defaultRateLimitPause)
	}
	return &Error{Method: method, Code: se.Err, Reason: o.reason, Kind: o.kind, Needed: se.Needed}
}
