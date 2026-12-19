package utils

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/madneal/gshark/global"
)

func TestSplitRecipients(t *testing.T) {
	got := splitRecipients("first@example.com, second@example.com;third@example.com\nfourth@example.com")
	want := []string{"first@example.com", "second@example.com", "third@example.com", "fourth@example.com"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestSplitRecipientsIgnoresEmptyValues(t *testing.T) {
	got := splitRecipients(" ; first@example.com,, ")
	if len(got) != 1 || got[0] != "first@example.com" {
		t.Fatalf("got %v", got)
	}
}

func TestBotSendReturnsErrorOnNon2xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("upstream error"))
	}))
	defer srv.Close()

	origURL := global.GVA_CONFIG.Wechat.Url
	global.GVA_CONFIG.Wechat.Url = srv.URL
	t.Cleanup(func() { global.GVA_CONFIG.Wechat.Url = origURL })

	if err := BotSend("test alert"); err == nil {
		t.Fatal("expected BotSend to return an error on HTTP 500, got nil")
	}
	if botHTTPClient == nil || botHTTPClient.Timeout <= 0 {
		t.Fatalf("expected botHTTPClient with positive timeout, got %#v", botHTTPClient)
	}
}
