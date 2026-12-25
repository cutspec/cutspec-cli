package apperr

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"testing"
)

func TestPublicMessage(t *testing.T) {
	cause := errors.New("pq: secret detail")
	err := fmt.Errorf("stage: %w", Public("check the file", cause))
	if msg, ok := PublicMessage(err); !ok || msg != "check the file" {
		t.Fatalf("message = %q, %v", msg, ok)
	}
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), "secret detail") {
		t.Fatalf("the log text lost its cause: %v", err)
	}
	if got := PublicOr(cause, "fallback"); got != "fallback" {
		t.Fatalf("an unmarked error shows %q", got)
	}
}

func TestTransportIgnoresCanceledCalls(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var up *UpstreamError
	if !errors.As(Transport(ctx, "r2", io.ErrUnexpectedEOF), &up) || up.Provider != "r2" {
		t.Fatal("a failed call must be marked")
	}
	cancel()
	if up = nil; errors.As(Transport(ctx, "r2", io.ErrUnexpectedEOF), &up) {
		t.Fatal("a call the caller gave up on must not be marked")
	}
}

func TestResponseCode(t *testing.T) {
	for body, want := range map[string]string{
		`{"error":{"code":"insufficient_quota"}}`: "insufficient_quota",
		`{"code":"Arrearage","message":"x"}`:      "Arrearage",
		`{"error":"text","code":7}`:               "",
		`<html>`:                                  "",
	} {
		if got := ResponseCode([]byte(body)); got != want {
			t.Errorf("%s: code = %q, want %q", body, got, want)
		}
	}
}

func TestWithoutURL(t *testing.T) {
	err := WithoutURL(&url.Error{Op: "Post", URL: "https://api.example/bot123:secret/send", Err: io.EOF})
	if strings.Contains(err.Error(), "secret") || !errors.Is(err, io.EOF) {
		t.Fatalf("err = %v", err)
	}
}
