package sdk

import (
	"time"

	"douyin/internal/opendy/internal/protocol/register"
	"douyin/internal/opendy/sdk/model"
)

const (
	DefaultAPIOrigin      = "https://api3-normal-c.amemv.com"
	DefaultRegisterOrigin = register.DefaultRegisterOrigin
)

// Logger receives diagnostic log lines with device identifiers redacted.
type Logger interface {
	Printf(format string, args ...any)
}

// Options configures a Client. Transport and ProfileStore are required when
// calling sdk.NewClient directly; adapters.NewClient supplies defaults.
type Options struct {
	Transport    Transport
	ProfileStore ProfileStore

	// Device sets the emulated Android handset for newly registered profiles.
	// Zero-valued fields fall back to model.DefaultDevice.
	Device model.Device

	// RetryAttempts bounds total attempts per request for transient failures
	// (transport, 429, 5xx). Values <= 1 disable retries.
	RetryAttempts int

	Logger Logger

	APIOrigin      string
	RegisterOrigin string

	// Now provides the current time; defaults to time.Now.
	Now func() time.Time
}
