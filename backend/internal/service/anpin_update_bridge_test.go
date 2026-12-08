package service

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"testing"
)

func TestAnpinVersionComparison(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"0.2.27-anpin.1", "0.2.27-anpin.2", true},
		{"v0.2.27-anpin.9", "v0.2.27-anpin.10", true},
		{"0.2.27-anpin.2", "0.2.27-anpin.2", false},
		{"0.2.27-anpin.2", "0.2.27", false},
		{"0.2.28-anpin.1", "0.2.27-anpin.99", false},
	} {
		if got := newerCustom(tc.a, tc.b); got != tc.want {
			t.Fatalf("%s %s: %v", tc.a, tc.b, got)
		}
	}
}
func TestAnpinBridgeUsesUnixSocket(t *testing.T) {
	path := filepath.Join(t.TempDir(), "u.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/check" {
			http.Error(w, "wrong path", 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidate":{"release":{"tag_name":"v0.2.27-anpin.2","name":"custom"}}}`))
	})}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()
	t.Setenv("ANPIN_UPDATE_SOCKET", path)
	s := NewUpdateService(nil, nil, "0.2.27-anpin.1", "release")
	info, err := s.CheckUpdate(context.Background(), true)
	if err != nil || !info.HasUpdate || info.LatestVersion != "0.2.27-anpin.2" {
		t.Fatalf("%+v %v", info, err)
	}
}
func TestAnpinBridgeFailsClosedWhenNotConfigured(t *testing.T) {
	t.Setenv("ANPIN_UPDATE_SOCKET", "")
	var value map[string]any
	if anpinRequest(context.Background(), "POST", "/update", &value) == nil {
		t.Fatal("missing socket must fail")
	}
}
