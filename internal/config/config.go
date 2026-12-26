// Package config holds the settings an instance is started with.
package config

import (
	"errors"
	"net"
	"path"
	"slices"
	"strings"
	"time"
)

type Config struct {
	// Domain is the instance's identity. With DebugLocalhost it may carry a port.
	Domain string
	// DataDir holds the database, uploaded media and certificates.
	DataDir string
	// Listen is a plain HTTP address for running behind a reverse proxy.
	// When empty the instance serves HTTPS on :443 and obtains its own certificate.
	Listen string
	// ProfilePath is where the owner's public profile page is served, "/" by default.
	// Setting it to another path such as "/profile" leaves "/" free when the domain
	// also hosts another website.
	ProfilePath string
	// DebugLocalhost switches federation to plain HTTP and allows loopback
	// addresses, so several instances can talk to each other on one machine.
	DebugLocalhost bool
	// DebugNoAuth lets anyone sign in as the owner without a passkey, for
	// tests and trying things out.
	DebugNoAuth bool
	// ManagedBy names what updates this copy of Atoll, such as apt, dnf or
	// docker, so that the update notice can say how. The packages and the
	// image set it; empty means it is updated by hand. Someone who hosts it for
	// the owner sets hosted, which hides the notice.
	ManagedBy    string
	PollInterval time.Duration
	// Seeds are instances to find others through when discovery is on, in
	// addition to the people the owner knows.
	Seeds []string
}

var reservedProfileRoots = []string{
	"api", "assets", "collections", "discover", "discovery", "groups", "insights",
	"login", "manage-groups", "mcp", "media", "notifications",
	"people", "posts", "settings", "setup", "timeline", "webmention",
}

func (c *Config) Validate() error {
	c.Domain = strings.ToLower(strings.TrimSpace(c.Domain))
	if c.Domain == "" {
		return errors.New("a domain is required (--domain or ATOLL_DOMAIN)")
	}
	if strings.ContainsAny(c.Domain, "/ @") {
		return errors.New("the domain must be a bare host name, such as alice.example")
	}
	if _, _, err := net.SplitHostPort(c.Domain); err == nil && !c.DebugLocalhost {
		return errors.New("the domain may carry a port only with --debug-localhost")
	}
	// A bare name such as "localhost" can never be an identity, and accepting
	// it would start a public HTTPS server for it: a mistyped trial run.
	if !c.DebugLocalhost && !strings.Contains(c.Domain, ".") {
		return errors.New("the domain must be a full name, such as alice.example; use --debug-localhost to try Atoll on localhost")
	}
	if c.DebugLocalhost && c.Listen == "" {
		return errors.New("--debug-localhost needs --listen")
	}
	// An instance on the internet without sign-in belongs to whoever finds it.
	if c.DebugNoAuth && !c.DebugLocalhost {
		return errors.New("--debug-no-auth is allowed only with --debug-localhost")
	}
	c.ManagedBy = strings.ToLower(strings.TrimSpace(c.ManagedBy))
	if err := c.validateProfilePath(); err != nil {
		return err
	}
	if c.DataDir == "" {
		c.DataDir = "data"
	}
	if c.PollInterval <= 0 {
		c.PollInterval = 5 * time.Minute
	}
	return nil
}

func (c *Config) validateProfilePath() error {
	p := strings.TrimSpace(c.ProfilePath)
	if p == "" || p == "/" {
		c.ProfilePath = "/"
		return nil
	}
	if strings.ContainsAny(p, " ?#\t\r\n") || !strings.HasPrefix(p, "/") {
		return errors.New("--profile-path must be a clean path starting with /, such as /profile")
	}
	p = strings.TrimRight(p, "/")
	if p == "" || path.Clean(p) != p {
		return errors.New("--profile-path must be a clean path starting with /, such as /profile")
	}
	first, _, _ := strings.Cut(strings.TrimPrefix(p, "/"), "/")
	if strings.HasPrefix(first, ".") || path.Ext(first) != "" || slices.Contains(reservedProfileRoots, first) {
		return errors.New("--profile-path cannot use a path reserved by Atoll")
	}
	c.ProfilePath = p
	return nil
}

func (c *Config) Scheme() string {
	if c.DebugLocalhost {
		return "http"
	}
	return "https"
}

// BaseURL is the origin of this instance, with no trailing slash.
func (c *Config) BaseURL() string {
	return c.Scheme() + "://" + c.Domain
}

// ProfileURL is the public address of the owner's profile page.
func (c *Config) ProfileURL() string {
	if c.ProfilePath == "" || c.ProfilePath == "/" {
		return c.BaseURL() + "/"
	}
	return c.BaseURL() + c.ProfilePath
}

// Hostname is the domain without any port.
func (c *Config) Hostname() string {
	if host, _, err := net.SplitHostPort(c.Domain); err == nil {
		return host
	}
	return c.Domain
}
