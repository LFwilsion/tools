package main

import (
	"encoding/base32"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"tools/internal/auth"
	"tools/internal/vault"
)

func TestProtectedAccountLifecycle(t *testing.T) {
	const password = "only-a-test-password"
	secret := base32.StdEncoding.EncodeToString([]byte("fixture-for-api-test"))
	store, err := vault.Open(filepath.Join(t.TempDir(), "test.db"), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	app := application{store: store, sessions: auth.New("owner", password), secure: true}
	handler := app.routes(fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("tools")}})
	var cookie *http.Cookie
	request := func(method, path, body, origin string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: status %d, want %d", method, path, w.Code, want)
		}
		return w
	}
	const exportRequest = `{"ids":[1],"format":"standard"}`
	rejected := request("POST", "/api/export", exportRequest, "", 401)
	if rejected.Header().Get("Cache-Control") != "no-store" || strings.Contains(rejected.Body.String(), "otpauth") {
		t.Fatal("unauthenticated export response")
	}
	request("GET", "/api/accounts", "", "", 401)
	request("POST", "/api/login", `{"password":"only-a-test-password"}`, "https://other.invalid", 403)
	request("POST", "/api/login", `{"password":"only-a-test-password"}`, "", 401)
	request("POST", "/api/login", `{"username":"other","password":"only-a-test-password"}`, "", 401)
	login := request("POST", "/api/login", `{"username":"owner","password":"only-a-test-password"}`, "", 200)
	cookies := login.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatal("missing login cookie")
	}
	cookie = cookies[0]
	if cookie.MaxAge != 7*24*60*60 || !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("session cookie flags")
	}
	request("POST", "/api/accounts", `{"issuer":"Example","account":"me","secret":"`+secret+`"}`, "", 201)
	request("POST", "/api/export", exportRequest, "https://other.invalid", 403)
	request("POST", "/api/export", `{"ids":[1.5],"format":"standard"}`, "", 400)
	failed := request("POST", "/api/export", `{"ids":[1,999],"format":"standard"}`, "", 404)
	if failed.Header().Get("Cache-Control") != "no-store" || strings.Contains(failed.Body.String(), "pages") || strings.Contains(failed.Body.String(), secret) {
		t.Fatal("partial export response")
	}
	for _, format := range []string{"standard", "migration"} {
		result := request("POST", "/api/export", strings.Replace(exportRequest, "standard", format, 1), "", 200)
		var out struct {
			Pages []vault.ExportPage `json:"pages"`
		}
		decoder := json.NewDecoder(result.Body)
		decoder.DisallowUnknownFields()
		if result.Header().Get("Cache-Control") != "no-store" || decoder.Decode(&out) != nil || len(out.Pages) != 1 || out.Pages[0].Label == "" || out.Pages[0].URI == "" {
			t.Fatal("export response", format)
		}
	}
	list := request("GET", "/api/accounts", "", "", 200)
	if list.Header().Get("Cache-Control") != "no-store" || !strings.Contains(list.Body.String(), `"code"`) || strings.Contains(list.Body.String(), secret) {
		t.Fatal("account list contract")
	}
	request("PATCH", "/api/accounts/1", `{"issuer":"Example","account":"home"}`, "", 200)
	request("PATCH", "/api/accounts/1", `{"issuer":"Example","account":"home","secret":"invalid!"}`, "", 400)
	request("PATCH", "/api/accounts/1", `{"issuer":"Personal","account":"updated","secret":"`+base32.StdEncoding.EncodeToString([]byte("replacement fixture"))+`"}`, "", 200)
	request("POST", "/api/accounts", `{"uri":"otpauth://totp/Old:user?secret=`+secret+`","issuer":"","account":"edited-before-save"}`, "", 201)
	list = request("GET", "/api/accounts", "", "", 200)
	if !strings.Contains(list.Body.String(), `"issuer":"","account":"edited-before-save"`) || !strings.Contains(list.Body.String(), `"issuer":"Personal","account":"updated"`) {
		t.Fatal("edited labels were not persisted")
	}
	request("DELETE", "/api/accounts/1", "", "https://other.invalid", 403)
	request("DELETE", "/api/accounts/1", "", "", 200)
	request("POST", "/api/logout", `{}`, "", 200)
	request("GET", "/api/accounts", "", "", 401)
}
