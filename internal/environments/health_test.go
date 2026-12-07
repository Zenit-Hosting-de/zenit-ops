package environments

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/netguard"
)

func TestProbeHealthBlocksRedirectToSelf(t *testing.T) {
	var selfHit atomic.Bool
	self := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		selfHit.Store(true)
		w.WriteHeader(http.StatusOK)
	}))
	defer self.Close()
	_, selfPort, _ := net.SplitHostPort(self.Listener.Addr().String())
	netguard.RegisterSelfListenAddr("127.0.0.1:" + selfPort)
	defer netguard.RegisterSelfListenAddr("")

	dev := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "http://127.0.0.1:"+selfPort+"/api/health", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer dev.Close()

	res := ProbeHealth(context.Background(), Environment{HealthURL: dev.URL + "/redirect"})
	if res.OK || !strings.Contains(res.Error, "Zenit Ops selbst") {
		t.Fatalf("expected self-target block, got %+v", res)
	}
	if selfHit.Load() {
		t.Fatal("probe reached the self handler")
	}

	if res := ProbeHealth(context.Background(), Environment{HealthURL: dev.URL + "/health"}); !res.OK {
		t.Fatalf("expected local dev server probe to succeed, got %+v", res)
	}
}
