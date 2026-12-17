package core

import (
	"errors"
	"strings"
)

// Config is the minimal shared configuration validated by core.
type Config struct {
	SystemType          string
	PlatformID          int32
	APIURL              string
	WSURL               string
	DataDir             string
	LogLevel            uint32
	IsLogStandardOutput bool
	LogFilePath         string
	OperationID         string
	DeviceID            string
	TLSCAPem            string
}

var ErrInvalidConfig = errors.New("core: invalid config")

// Validate checks required fields and trims URLs.
func (c *Config) Validate() error {
	if strings.TrimSpace(c.APIURL) == "" {
		return NewError(KindInvalidArgument, 0, "", "APIURL is required", ErrInvalidConfig)
	}
	if strings.TrimSpace(c.WSURL) == "" {
		return NewError(KindInvalidArgument, 0, "", "WSURL is required", ErrInvalidConfig)
	}
	if c.PlatformID == 0 {
		return NewError(KindInvalidArgument, 0, "", "PlatformID is required", ErrInvalidConfig)
	}
	c.APIURL = strings.TrimSpace(c.APIURL)
	c.WSURL = strings.TrimSpace(c.WSURL)
	c.OperationID = strings.TrimSpace(c.OperationID)
	c.DeviceID = strings.TrimSpace(c.DeviceID)
	c.TLSCAPem = strings.TrimSpace(c.TLSCAPem)
	if _, err := NewTLSConfig(c.TLSCAPem); err != nil {
		return NewError(KindInvalidArgument, 0, "", err.Error(), err)
	}
	return nil
}

// DefaultOperationID keeps legacy-compatible default operation IDs.
func (c *Config) DefaultOperationID() string {
	if c.OperationID == "" {
		return "aim-sdk"
	}
	return c.OperationID
}

