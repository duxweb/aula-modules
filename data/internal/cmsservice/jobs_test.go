package cmsservice

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/duxweb/aula"
)

func TestWebhookDelivery(t *testing.T) {
	ctx := context.Background()
	if conn, err := aula.SafeHTTPTransport().DialContext(ctx, "tcp", "127.0.0.1:80"); err == nil {
		conn.Close()
		t.Fatal("unexpected loopback connection")
	}
	if err := sendWebhook(ctx, "http://127.0.0.1:80/hook", aula.CMSEntryCreatedEvent, aula.CMSEntryEventPayload{}); err == nil {
		t.Fatal("accepted loopback webhook destination")
	}
	if err := sendWebhook(ctx, "file:///unused", aula.CMSEntryCreatedEvent, aula.CMSEntryEventPayload{}); err == nil {
		t.Fatal("accepted an invalid destination")
	}
	var received struct {
		Event string
		Data  aula.CMSEntryEventPayload
	}
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" {
			t.Error("invalid webhook request")
		}
		if r.URL.Path == "/unavailable" {
			w.WriteHeader(503)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Error(err)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer sink.Close()
	client := sink.Client()
	if err := postWebhook(ctx, client, sink.URL, aula.CMSEntryUpdatedEvent, aula.CMSEntryEventPayload{EntryID: 9}); err != nil {
		t.Fatal(err)
	}
	if received.Event != aula.CMSEntryUpdatedEvent || received.Data.EntryID != 9 {
		t.Fatal(received)
	}
	if err := postWebhook(ctx, client, sink.URL+"/unavailable", aula.CMSEntryUpdatedEvent, received.Data); err == nil {
		t.Fatal("failed delivery must be retried by the queue")
	}
}
