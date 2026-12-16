package core

import (
	"context"
	"strings"
)

// Field is a structured log field. Values must never contain credentials.
type Field struct {
	Key   string
	Value any
}

// Logger is the injectable logging contract used by shared infrastructure.
type Logger interface {
	Debug(ctx context.Context, msg string, fields ...Field)
	Info(ctx context.Context, msg string, fields ...Field)
	Warn(ctx context.Context, msg string, fields ...Field)
	Error(ctx context.Context, msg string, err error, fields ...Field)
	With(fields ...Field) Logger
}

type nopLogger struct{}

func (nopLogger) Debug(context.Context, string, ...Field)        {}
func (nopLogger) Info(context.Context, string, ...Field)         {}
func (nopLogger) Warn(context.Context, string, ...Field)         {}
func (nopLogger) Error(context.Context, string, error, ...Field) {}
func (nopLogger) With(...Field) Logger                           { return nopLogger{} }

// NopLogger discards all logs.
func NopLogger() Logger { return nopLogger{} }

// sensitiveFieldKeys covers token/secret/password/private-key material.
func isSensitiveKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	if k == "" {
		return false
	}
	for _, s := range []string{"token", "secret", "password", "passwd", "authorization", "cookie", "private_key", "privatekey", "api_key", "apikey"} {
		if strings.Contains(k, s) {
			return true
		}
	}
	return false
}

// RedactFields returns a sanitized copy of fields.
func RedactFields(fields []Field) []Field {
	if len(fields) == 0 {
		return nil
	}
	out := make([]Field, 0, len(fields))
	for _, f := range fields {
		if isSensitiveKey(f.Key) {
			out = append(out, Field{Key: f.Key, Value: "[REDACTED]"})
			continue
		}
		if s, ok := f.Value.(string); ok && looksLikeCredential(s) {
			out = append(out, Field{Key: f.Key, Value: "[REDACTED]"})
			continue
		}
		out = append(out, f)
	}
	return out
}

func looksLikeCredential(s string) bool {
	l := strings.ToLower(s)
	return strings.HasPrefix(l, "bearer ") || strings.HasPrefix(l, "basic ")
}

// SanitizingLogger wraps any injected logger and guarantees credential fields are redacted.
type SanitizingLogger struct {
	inner Logger
	base  []Field
}

func NewSanitizingLogger(inner Logger) Logger {
	if inner == nil {
		return NopLogger()
	}
	return &SanitizingLogger{inner: inner}
}

func (l *SanitizingLogger) fields(f []Field) []Field {
	all := make([]Field, 0, len(l.base)+len(f))
	all = append(all, l.base...)
	all = append(all, f...)
	return RedactFields(all)
}

func (l *SanitizingLogger) Debug(ctx context.Context, msg string, f ...Field) {
	l.inner.Debug(ctx, msg, l.fields(f)...)
}
func (l *SanitizingLogger) Info(ctx context.Context, msg string, f ...Field) {
	l.inner.Info(ctx, msg, l.fields(f)...)
}
func (l *SanitizingLogger) Warn(ctx context.Context, msg string, f ...Field) {
	l.inner.Warn(ctx, msg, l.fields(f)...)
}
func (l *SanitizingLogger) Error(ctx context.Context, msg string, err error, f ...Field) {
	l.inner.Error(ctx, msg, err, l.fields(f)...)
}
func (l *SanitizingLogger) With(f ...Field) Logger {
	cp := &SanitizingLogger{inner: l.inner}
	cp.base = append(append([]Field{}, l.base...), f...)
	return cp
}
