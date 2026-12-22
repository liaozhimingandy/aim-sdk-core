package qr

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"aim/aim-sdk-core/core"
)

// inviteTokenPattern matches the Server token format: 32 random bytes encoded
// with Base64 Raw URL encoding (43 characters, no padding).
var inviteTokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// officialInviteHosts is the explicit allowlist of hosts trusted for absolute
// invitation links. Keep this list intentionally narrow; an arbitrary host is
// rejected even when its path looks like /invite/{token}.
var officialInviteHosts = map[string]struct{}{
	"aim.alsoapp.com": {},
	"www.alsoapp.com": {},
	"im.alsoapp.com":  {},
	"alsoapp.com":     {},
}

// ParseInviteToken normalizes a Server token, relative invite path, or absolute
// invite URL into the clear-text token accepted by the Server.
//
// Supported forms:
//   - <43-char token>
//   - /invite/<43-char token>
//   - https://<official-host>/invite/<43-char token> (optional single trailing
//     slash, query string and fragment are ignored after validation)
//
// Compatibility policy:
//   - only https is accepted for absolute URLs;
//   - only the official host allowlist is accepted;
//   - the old aim-qr:// protocol and any extra path segment are rejected;
//   - a token must match the Server Base64URL token format.
func ParseInviteToken(raw string) (string, error) {
	input := strings.TrimSpace(raw)
	if input == "" {
		return "", invalidInviteArgument("invite token or link is empty")
	}

	if strings.HasPrefix(strings.ToLower(input), "aim-qr://") {
		return "", invalidInviteArgument("legacy aim-qr:// invite links are not supported; use the server /invite/{token} link")
	}

	if strings.HasPrefix(input, "/") {
		return parseInvitePath(input, true)
	}

	lower := strings.ToLower(input)
	if strings.Contains(lower, "://") || strings.HasPrefix(lower, "//") {
		u, err := url.Parse(input)
		if err != nil {
			return "", invalidInviteArgument("invalid invite link: " + err.Error())
		}
		if !strings.EqualFold(u.Scheme, "https") {
			return "", invalidInviteArgument("invite link must use https")
		}
		if u.User != nil {
			return "", invalidInviteArgument("invite link must not contain user info")
		}
		host := strings.ToLower(u.Hostname())
		if host == "" {
			return "", invalidInviteArgument("invite link host is empty")
		}
		if u.Port() != "" {
			return "", invalidInviteArgument("invite link must not contain a port")
		}
		if _, ok := officialInviteHosts[host]; !ok {
			return "", invalidInviteArgument("untrusted invite link host: " + host)
		}
		return parseInvitePath(u.Path, false)
	}

	return validateToken(input)
}

func parseInvitePath(path string, relative bool) (string, error) {
	if !relative {
		if !strings.HasPrefix(path, "/invite/") {
			return "", invalidInviteArgument("invite link path must be /invite/{token}")
		}
	}
	rest := strings.TrimPrefix(path, "/invite/")
	if rest == path || rest == "" {
		return "", invalidInviteArgument("invite link path must be /invite/{token}")
	}
	// Accept one optional trailing slash for compatibility with shared links,
	// while the canonical Server output remains /invite/{token}.
	if strings.HasSuffix(rest, "/") {
		rest = strings.TrimSuffix(rest, "/")
	}
	if rest == "" || strings.Contains(rest, "/") {
		return "", invalidInviteArgument("invite link path must be /invite/{token}")
	}
	return validateToken(rest)
}

func validateToken(token string) (string, error) {
	if !inviteTokenPattern.MatchString(token) {
		return "", invalidInviteArgument("invalid invite token format")
	}
	return token, nil
}

func invalidInviteArgument(message string) error {
	return core.NewError(core.KindInvalidArgument, CodeInvalidInviteArgument, "", fmt.Sprintf("qr: %s", message), nil)
}
