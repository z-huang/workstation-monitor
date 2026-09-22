package allowlist

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParse(t *testing.T) {
	l, err := Parse("127.0.0.1, 10.0.0.0/8, ::1, 2001:db8::/32")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		ip   string
		want bool
	}{
		{"127.0.0.1", true},
		{"127.0.0.2", false},
		{"10.1.2.3", true},
		{"11.0.0.1", false},
		{"::1", true},
		{"2001:db8::1", true},
		{"2001:db9::1", false},
	}
	for _, tc := range cases {
		got := l.Contains(net.ParseIP(tc.ip))
		if got != tc.want {
			t.Errorf("Contains(%s) = %v, want %v", tc.ip, got, tc.want)
		}
	}
}

func TestParseEmpty(t *testing.T) {
	l, err := Parse("")
	if err != nil {
		t.Fatal(err)
	}
	if !l.Empty() {
		t.Fatal("expected empty list")
	}
	if !l.Contains(net.ParseIP("8.8.8.8")) {
		t.Fatal("empty list should allow all")
	}
}

func TestParseInvalid(t *testing.T) {
	if _, err := Parse("not-an-ip"); err == nil {
		t.Fatal("expected error")
	}
	if _, err := Parse("10.0.0.0/99"); err == nil {
		t.Fatal("expected error")
	}
}

func TestMiddleware(t *testing.T) {
	l, err := Parse("127.0.0.1,10.0.0.0/8")
	if err != nil {
		t.Fatal(err)
	}
	h := l.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	allowed := httptest.NewRequest(http.MethodGet, "/", nil)
	allowed.RemoteAddr = "10.0.0.5:12345"
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, allowed)
	if rr.Code != http.StatusOK {
		t.Fatalf("allowed: got %d", rr.Code)
	}

	denied := httptest.NewRequest(http.MethodGet, "/", nil)
	denied.RemoteAddr = "192.168.1.1:12345"
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, denied)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("denied: got %d", rr.Code)
	}
}
