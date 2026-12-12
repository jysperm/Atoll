// Package config holds the settings an instance is started with.
package config

import (
	"errors"
	"net"
	"strings"
	"time"
)

type Config struct {
	// Domain is the instance's identity. In dev mode it may carry a port.
	Domain string
	// DataDir holds the database, uploaded media and certificates.
	DataDir string
	// Listen is a plain HTTP address for running behind a reverse proxy.
	// When empty the instance serves HTTPS on :443 and obtains its own certificate.
	Listen string
	// Dev switches federation to plain HTTP and allows loopback addresses,
	// so several instances can talk to each other on one machine.
	Dev          bool
	PollInterval time.Duration
}

func (c *Config) Validate() error {
	c.Domain = strings.ToLower(strings.TrimSpace(c.Domain))
	if c.Domain == "" {
		return errors.New("a domain is required (--domain or ATOLL_DOMAIN)")
	}
	if strings.ContainsAny(c.Domain, "/ @") {
		return errors.New("the domain must be a bare host name, such as alice.example")
	}
	if _, _, err := net.SplitHostPort(c.Domain); err == nil && !c.Dev {
		return errors.New("the domain may carry a port only in dev mode")
	}
	// A bare name such as "localhost" can never be an identity, and accepting
	// it would start a public HTTPS server for it: a mistyped trial run.
	if !c.Dev && !strings.Contains(c.Domain, ".") {
		return errors.New("the domain must be a full name, such as alice.example; use --dev to try Atoll on localhost")
	}
	if c.Dev && c.Listen == "" {
		return errors.New("dev mode needs --listen")
	}
	if c.DataDir == "" {
		c.DataDir = "data"
	}
	if c.PollInterval <= 0 {
		c.PollInterval = 5 * time.Minute
	}
	return nil
}

func (c *Config) Scheme() string {
	if c.Dev {
		return "http"
	}
	return "https"
}

// BaseURL is the origin of this instance, with no trailing slash.
func (c *Config) BaseURL() string {
	return c.Scheme() + "://" + c.Domain
}

// Hostname is the domain without any dev-mode port.
func (c *Config) Hostname() string {
	if host, _, err := net.SplitHostPort(c.Domain); err == nil {
		return host
	}
	return c.Domain
}
