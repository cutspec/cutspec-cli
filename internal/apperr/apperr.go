// Package apperr marks errors with what the rest of the service needs to know
// about them: which text a customer may read, and which upstream provider
// failed. Everything else in an error is for the logs only.
package apperr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

type publicError struct {
	msg string
	err error
}

func (e *publicError) Error() string {
	if e.err != nil {
		return e.err.Error()
	}
	return e.msg
}

func (e *publicError) Unwrap() error { return e.err }

// Public returns an error a customer sees as msg. err is the full error for
// the logs; nil when msg says everything.
func Public(msg string, err error) error { return &publicError{msg: msg, err: err} }

// Publicf is Public for an error with nothing to hide.
func Publicf(format string, args ...any) error {
	return Public(fmt.Sprintf(format, args...), nil)
}

// PublicMessage returns the text of err that a customer may read, if any.
func PublicMessage(err error) (string, bool) {
	var p *publicError
	if errors.As(err, &p) {
		return p.msg, true
	}
	return "", false
}

// PublicOr returns the text of err that a customer may read, or fallback.
func PublicOr(err error, fallback string) string {
	if msg, ok := PublicMessage(err); ok {
		return msg
	}
	return fallback
}

// UpstreamError is a failed call to a provider this service depends on. Only
// the code that made the call creates one, so alerts never have to guess from
// an error text, which can repeat what a customer sent.
type UpstreamError struct {
	Provider string // alert provider name, such as "fish_audio"
	Status   int    // HTTP status; 0 when no response arrived
	Code     string // error code in the response, "" when unknown
	Rejected bool   // the provider refuses such requests until something is fixed
	Err      error
}

func (e *UpstreamError) Error() string {
	if e.Err != nil {
		return e.Err.Error()
	}
	return fmt.Sprintf("%s returned HTTP %d", e.Provider, e.Status)
}

func (e *UpstreamError) Unwrap() error { return e.Err }

// Upstream marks err as the provider's answer with an error status.
func Upstream(provider string, status int, code string, err error) error {
	return &UpstreamError{Provider: provider, Status: status, Code: code, Err: err}
}

// Transport marks err as a call that got no answer. When ctx is done the
// caller gave up, which says nothing about the provider.
func Transport(ctx context.Context, provider string, err error) error {
	if err == nil || ctx.Err() != nil {
		return err
	}
	return &UpstreamError{Provider: provider, Err: err}
}

// ResponseCode reads the error code of a JSON error response:
// {"error": {"code": ...}} or {"code": ...}.
func ResponseCode(body []byte) string {
	var out struct {
		Error json.RawMessage `json:"error"`
		Code  any             `json:"code"`
	}
	if json.Unmarshal(body, &out) != nil {
		return ""
	}
	var inner struct {
		Code any `json:"code"`
	}
	if json.Unmarshal(out.Error, &inner) == nil {
		if s, ok := inner.Code.(string); ok && s != "" {
			return s
		}
	}
	s, _ := out.Code.(string)
	return s
}

// WithoutURL drops the request URL that net/http puts into its errors: it can
// hold a token or the address of an internal service.
func WithoutURL(err error) error {
	var ue *url.Error
	if !errors.As(err, &ue) || ue.Err == nil {
		return err
	}
	return fmt.Errorf("%s: %w", strings.ToLower(ue.Op), ue.Err)
}
