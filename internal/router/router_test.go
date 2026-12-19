package router

import (
	"crypto/ed25519"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/atomreforge/daizy-night-server/internal/config"
	"github.com/atomreforge/daizy-night-server/internal/consts"
	"github.com/atomreforge/daizy-night-server/internal/crypto"
	"github.com/atomreforge/daizy-night-server/internal/handler"
	"github.com/atomreforge/daizy-night-server/internal/model"
	"github.com/labstack/echo/v5"
)

// newAuthTestRouter builds the real route table with a minimal crypto
// provider; handler services stay nil because these tests only exercise
// middleware authentication and the dependency-free ping handler.
func newAuthTestRouter(t *testing.T) (*echo.Echo, *crypto.ProviderCrypto) {
	t.Helper()

	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	pc := &crypto.ProviderCrypto{
		JwtAccessTokenEnckey:  priv,
		JwtAccessTokenDeckey:  pub,
		AccessTokenExpireTime: time.Hour,
	}
	h := &handler.HandlerComplex{}
	return New(h, pc, &config.Config{}), pc
}

func TestPingRequiresAuthenticationAndReportsVersion(t *testing.T) {
	e, pc := newAuthTestRouter(t)

	// unauthenticated -> 401
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/ping", nil)
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated ping status = %d, want 401", rec.Code)
	}

	// any authenticated user (role user) -> 200 + "server ok version <version>"
	tok, err := pc.SignAccessToken(model.JwtAccessTokenPayload{
		Uid:      1,
		Username: "alice",
		Role:     consts.User,
	})
	if err != nil {
		t.Fatalf("sign access token: %v", err)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/ping", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("authenticated ping status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}

	var resp struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode ping body: %v (body: %s)", err, rec.Body.String())
	}
	want := "server ok version " + consts.Version
	if resp.Message != want {
		t.Fatalf("ping message = %q, want %q", resp.Message, want)
	}
}

// Security invariant: only the three anonymous endpoints (register / login /
// refresh-access-token) are reachable without a token; every other route must
// answer 401 before any handler runs.
func TestAllNonAnonymousRoutesRequireToken(t *testing.T) {
	e, _ := newAuthTestRouter(t)

	cases := []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/user/signout", `{"refresh_token":"x","session":[]}`},
		{http.MethodGet, "/api/v1/user/alice/info", ""},
		{http.MethodGet, "/api/v1/user/alice/calendar", ""},
		{http.MethodPut, "/api/v1/user/alice/calendar", `{"records":[]}`},
		{http.MethodDelete, "/api/v1/user/alice/calendar", ""},
		{http.MethodGet, "/api/v1/ping", ""},
		{http.MethodGet, "/api/v1/public/health/db", ""},
		{http.MethodGet, "/api/v1/public/notif/get/single", `{"nid":1}`},
		{http.MethodGet, "/api/v1/public/notif/get/batch", `{"nid_begin":1,"nid_end":2}`},
		{http.MethodGet, "/api/v1/public/notif/get/update", `{"client_latest_nid":0}`},
		{http.MethodGet, "/api/v1/public/user/alice/info", ""},
		{http.MethodGet, "/api/v1/public/user/alice/calendar", ""},
		{http.MethodPost, "/api/v1/admin/sudo", ""},
		{http.MethodPost, "/api/v1/admin/notif/create", `{"Md":{"md_title":"x","md_content":"y"},"TitlePreview":"x","Levels":{}}`},
		{http.MethodPost, "/api/v1/admin/notif/post", `{"nid":1}`},
		{http.MethodPost, "/api/v1/admin/notif/update", `{"Nid":1,"Md":{"md_title":"x","md_content":"y"},"TitlePreview":"x","Levels":{}}`},
		{http.MethodDelete, "/api/v1/admin/notif/delete", `{"nid":1}`},
		{http.MethodPost, "/api/v1/admin/notif/withdraw", `{"nid":1}`},
	}

	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			if tc.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401 (body: %s)", rec.Code, rec.Body.String())
			}
		})
	}
}
