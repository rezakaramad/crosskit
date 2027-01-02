package slack

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// A Reason says what a Slack error means for the managed resource. It is used
// as the condition reason and tells an operator what to do.
type Reason string

// Reasons, see "Error mapping" in DESIGN.md.
const (
	ReasonProvisionerNotInChannel Reason = "ProvisionerNotInChannel"
	ReasonNameTakenByOther        Reason = "NameTakenByOther"
	ReasonInvalidName             Reason = "InvalidName"
	ReasonChannelArchived         Reason = "ChannelArchived"
	ReasonChannelNotFound         Reason = "ChannelNotFound"
	ReasonUserNotFound            Reason = "UserNotFound"
	ReasonInviteNotAllowed        Reason = "InviteNotAllowed"
	ReasonActionNotAllowed        Reason = "ActionNotAllowed"
	ReasonCannotArchive           Reason = "CannotArchive"
	ReasonDeleteNotSupported      Reason = "DeleteNotSupported"
	ReasonAuthFailed              Reason = "AuthFailed"
	ReasonMissingScope            Reason = "MissingScope"
	ReasonRateLimited             Reason = "RateLimited"
	ReasonSlackError              Reason = "SlackError"
)

func (r Reason) action() string {
	switch r {
	case ReasonProvisionerNotInChannel:
		return "the provisioning bot is not in the channel; a human must add it back"
	case ReasonNameTakenByOther:
		return "the name belongs to a channel this bot did not create; set crossplane.io/external-name by hand or pick another name"
	case ReasonInvalidName:
		return "Slack rejected the channel name; fix spec.forProvider.name"
	case ReasonChannelArchived:
		return "the channel is archived; its Channel unarchives it"
	case ReasonUserNotFound:
		return "the user is not in the workspace or is deactivated; retried at the poll interval"
	case ReasonInviteNotAllowed:
		return "guest, deactivated or restricted user; a human decides"
	case ReasonActionNotAllowed:
		return "Slack does not allow this; a human decides"
	case ReasonCannotArchive:
		return "this channel cannot be archived"
	case ReasonDeleteNotSupported:
		return "use actionOnDestroy Archive, or configure the admin token (Enterprise Grid only)"
	case ReasonAuthFailed:
		return "check the token and its refresh"
	case ReasonMissingScope:
		return "add the scope to the Slack app and reinstall it"
	case ReasonChannelNotFound, ReasonRateLimited, ReasonSlackError:
		return ""
	}
	return ""
}

// A Kind says how the caller should retry.
type Kind int

// Kinds of errors.
const (
	// KindTemporary is retried with back-off.
	KindTemporary Kind = iota
	// KindPermanent needs a change outside the provider; retry no faster than the poll interval.
	KindPermanent
	// KindAuth means the token was rejected.
	KindAuth
	// KindConfig means the Slack app is misconfigured.
	KindConfig
)

// An Error is a Slack API error mapped for one method. It never contains
// tokens or response bodies.
type Error struct {
	Method string
	// Code is Slack's error code, e.g. name_taken.
	Code   string
	Reason Reason
	Kind   Kind
	// Needed is the missing scope reported with missing_scope.
	Needed string
	// RetryAfter is set for rate limit errors.
	RetryAfter time.Duration
}

func (e *Error) Error() string {
	msg := fmt.Sprintf("slack %s: %s", e.Method, e.Code)
	if e.Needed != "" {
		msg += " (needs " + e.Needed + ")"
	}
	if e.RetryAfter > 0 {
		msg += fmt.Sprintf(" (retry after %s)", e.RetryAfter)
	}
	if a := e.Reason.action(); a != "" {
		msg += ": " + string(e.Reason) + ": " + a
	}
	return msg
}

// ReasonOf returns the Reason of a Slack error, or "" for other errors.
func ReasonOf(err error) Reason {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Reason
	}
	return ""
}

// KindOf returns the Kind of a Slack error. Other errors are temporary.
func KindOf(err error) Kind {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Kind
	}
	return KindTemporary
}

func rateLimited(method string, retryAfter time.Duration) *Error {
	return &Error{Method: method, Code: "ratelimited", Reason: ReasonRateLimited, Kind: KindTemporary, RetryAfter: retryAfter}
}

// Slack error codes that mean different things per method.
const (
	codeNotInChannel    = "not_in_channel"
	codeChannelNotFound = "channel_not_found"
	codeIsArchived      = "is_archived"
)

// outcome of a Slack error code for one method.
type outcome struct {
	success bool
	reason  Reason
	kind    Kind
}

// classify maps a Slack error code per method: the same code can mean "done"
// for one call and "broken" for another.
func classify(method, code string) outcome {
	if o, ok := classifyForMethod(method, code); ok {
		return o
	}
	return classifyCommon(code)
}

func classifyForMethod(method, code string) (outcome, bool) {
	done := outcome{success: true}
	notInChannel := outcome{reason: ReasonProvisionerNotInChannel, kind: KindPermanent}
	channelArchived := outcome{reason: ReasonChannelArchived, kind: KindTemporary}

	switch method {
	case methodInvite:
		switch code {
		case "already_in_channel":
			return done, true
		case codeNotInChannel:
			return notInChannel, true
		case codeIsArchived:
			return channelArchived, true
		}
	case methodKick:
		switch code {
		case codeNotInChannel, codeChannelNotFound:
			return done, true
		}
	case methodArchive:
		switch code {
		case "already_archived", codeChannelNotFound:
			return done, true
		case codeNotInChannel:
			return notInChannel, true
		}
	case methodUnarchive:
		if code == "not_archived" {
			return done, true
		}
	case methodRename, methodSetTopic, methodSetPurpose:
		switch code {
		case codeNotInChannel:
			return notInChannel, true
		case codeIsArchived:
			return channelArchived, true
		}
	case methodAdminDelete:
		switch code {
		case codeChannelNotFound:
			return done, true
		case "not_allowed_token_type", "not_an_admin", "feature_not_enabled", "team_access_not_granted":
			return outcome{reason: ReasonDeleteNotSupported, kind: KindPermanent}, true
		}
	}
	return outcome{}, false
}

func classifyCommon(code string) outcome {
	switch code {
	case "name_taken":
		return outcome{reason: ReasonNameTakenByOther, kind: KindPermanent}
	case codeChannelNotFound:
		return outcome{reason: ReasonChannelNotFound, kind: KindTemporary}
	case "user_not_found", "no_user", "users_not_found":
		return outcome{reason: ReasonUserNotFound, kind: KindPermanent}
	case "cant_invite", "user_is_restricted", "invitee_cant_see_channel", "ura_max_channels":
		return outcome{reason: ReasonInviteNotAllowed, kind: KindPermanent}
	case "cant_kick_self", "restricted_action", "cant_kick_from_general", "no_permission":
		return outcome{reason: ReasonActionNotAllowed, kind: KindPermanent}
	case "cant_archive_general", "cant_archive_required":
		return outcome{reason: ReasonCannotArchive, kind: KindPermanent}
	case "invalid_auth", "not_authed", "token_expired", "token_revoked", "account_inactive", "invalid_refresh_token":
		return outcome{reason: ReasonAuthFailed, kind: KindAuth}
	case "missing_scope":
		return outcome{reason: ReasonMissingScope, kind: KindConfig}
	case "ratelimited":
		return outcome{reason: ReasonRateLimited, kind: KindTemporary}
	}
	if strings.HasPrefix(code, "invalid_name") {
		return outcome{reason: ReasonInvalidName, kind: KindPermanent}
	}
	return outcome{reason: ReasonSlackError, kind: KindTemporary}
}
