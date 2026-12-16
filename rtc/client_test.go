package rtc

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPClientParsesCallAndJoin(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("token") != "user-token" {
			t.Errorf("missing token header")
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/rtc/start_call":
			writeEnvelope(w, map[string]any{"call": map[string]any{
				"callID": "c1", "roomName": "aim-c1", "callType": 2,
				"callerID": "alice", "calleeID": "bob", "state": 2,
			}})
		case "/rtc/accept_call":
			writeEnvelope(w, map[string]any{
				"call": map[string]any{"callID": "c1", "state": 3, "answeredTime": 123},
				"join": map[string]any{"callID": "c1", "roomName": "aim-c1", "identity": "bob_dev", "url": "ws://lk", "token": "jwt"},
			})
		case "/rtc/get_incoming_calls":
			writeEnvelope(w, map[string]any{"calls": []map[string]any{{"callID": "c2", "state": 2}}})
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := NewHTTPClient(srv.URL, "user-token")
	ctx := context.Background()

	call, err := c.StartCall(ctx, "bob", CallTypeVideo, "dev")
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if call.CallID != "c1" || call.CallType != 2 {
		t.Fatalf("unexpected call: %+v", call)
	}

	acc, join, err := c.AcceptCall(ctx, "c1", "dev")
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	if acc.State != 3 || join.Token != "jwt" || join.Identity != "bob_dev" {
		t.Fatalf("unexpected accept: %+v %+v", acc, join)
	}

	incoming, err := c.ListIncoming(ctx)
	if err != nil {
		t.Fatalf("incoming: %v", err)
	}
	if len(incoming) != 1 || incoming[0].CallID != "c2" {
		t.Fatalf("unexpected incoming: %+v", incoming)
	}
}

func TestHTTPClientMapsServerErrors(t *testing.T) {
	cases := []struct {
		code int
		want error
	}{
		{1801, ErrCallNotFound},
		{1802, ErrIllegalTransition},
		{1803, ErrNoPermission},
		{1804, ErrCallBusy},
		{1805, ErrCallTerminated},
		{1806, ErrRTCDisabled},
		{1807, ErrInvalidArgs},
		{1808, ErrDeviceUnauthorized},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeEnvelopeCode(w, tc.code, "server message")
		}))
		c := NewHTTPClient(srv.URL, "t")
		_, _, err := c.AcceptCall(context.Background(), "c1", "dev")
		srv.Close()
		if err == nil {
			t.Fatalf("code=%d expected error", tc.code)
		}
		if !isErr(err, tc.want) {
			t.Fatalf("code=%d want %v, got %v", tc.code, tc.want, err)
		}
	}
}

func isErr(err, target error) bool {
	for err != nil {
		if err == target {
			return true
		}
		type unwrapper interface{ Unwrap() error }
		u, ok := err.(unwrapper)
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

func writeEnvelope(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"errCode": 0, "errMsg": "", "data": data})
}

func writeEnvelopeCode(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"errCode": code, "errMsg": msg, "data": nil})
}
