package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	"tools/internal/auth"
	"tools/internal/vault"
)

func TestAutofillAPI(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store, err := vault.Open(":memory:", make([]byte, 32))
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		issued := time.Now()
		app := application{store: store, sessions: auth.New("owner", "fixture")}
		handler := app.routes(fstest.MapFS{})
		var cookie *http.Cookie
		request := func(method, path, body string, status int) map[string]any {
			t.Helper()
			r := httptest.NewRequest(method, path, strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			if cookie != nil {
				r.AddCookie(cookie)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != status {
				t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, status, w.Body.String())
			}
			if w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("missing no-store")
			}
			var got map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			return got
		}
		const lists = "/api/autofill/accounts?origin="
		const codes = "/api/autofill/code"
		const site = "https://example.test"
		const selected = `{"id":1,"origin":"https://example.test"}`
		request("GET", lists+site, "", 401)
		request("POST", codes, selected, 401)
		tok, ok := app.sessions.Login("owner", "fixture")
		if !ok {
			t.Fatal("login")
		}
		cookie = &http.Cookie{Name: sessionCookie, Value: tok}
		request("POST", "/api/accounts", `{"issuer":"Site","account":"old","secret":"MY======","origins":["HTTPS://Example.TEST:443/"]}`, 201)
		request("PATCH", "/api/accounts/1", `{"issuer":"Site","account":"renamed"}`, 200)
		request("PATCH", "/api/accounts/1", `{"secret":"MZXQ===="}`, 200)
		request("PATCH", "/api/accounts/1", `{"origins":["http://example.test"]}`, 400)
		request("GET", lists+url.QueryEscape(site+"/path"), "", 400)
		for _, other := range []string{"https://sub.example.test", "https://example.test.evil.test", "https://example.test:444"} {
			got := request("GET", lists+other, "", 200)
			if !reflect.DeepEqual(got, map[string]any{"accounts": []any{}}) {
				t.Fatal(got)
			}
			request("POST", codes, `{"id":1,"origin":"`+other+`"}`, 404)
		}
		time.Sleep(6 * time.Minute)
		got := request("GET", lists+url.QueryEscape("HTTPS://EXAMPLE.test:443/"), "", 200)
		want := map[string]any{"accounts": []any{map[string]any{"id": float64(1), "issuer": "Site", "account": "renamed"}}}
		if !reflect.DeepEqual(got, want) {
			t.Fatal(got)
		}
		time.Sleep(6 * time.Minute)
		entries, err := store.List(time.Now())
		if err != nil || len(entries) != 1 {
			t.Fatal(entries, err)
		}
		got = request("POST", codes, selected, 200)
		want = map[string]any{"code": entries[0].Code, "expiresAt": float64(entries[0].ExpiresAt), "serverTime": float64(time.Now().Unix())}
		if !reflect.DeepEqual(got, want) {
			t.Fatal(got)
		}
		time.Sleep(6 * time.Minute)
		request("PATCH", "/api/accounts/1", `{"origins":[]}`, 200)
		request("POST", codes, selected, 404)
		request("PATCH", "/api/accounts/1", `{"origins":["http://localhost:8080", "https://localhost:8443"]}`, 200)
		for _, origin := range []string{"http://localhost:8080", "https://localhost:8443"} {
			got := request("GET", lists+origin, "", 200)
			if len(got["accounts"].([]any)) != 1 {
				t.Fatal(got)
			}
		}
		request("POST", codes, `{"id":1,"origin":"https://localhost:8080"}`, 404)
		request("POST", codes, selected, 404)
		request("DELETE", "/api/accounts/1", "", 200)
		time.Sleep(6 * time.Minute)
		request("POST", codes, `{"id":1,"origin":"http://localhost:8080"}`, 404)
		request("GET", "/api/accounts", "", 200)
		const matches = "/api/autofill/matches"
		request("POST", "/api/accounts", `{"account":"site","secret":"MY======","origins":["https://route.example"]}`, 201)
		request("POST", "/api/accounts", `{"account":"child","secret":"MY======","rules":[{"url":"https://route.example/#/child/","mode":"prefix"}]}`, 201)
		request("POST", "/api/accounts", `{"account":"nested","secret":"MY======","rules":[{"url":"https://route.example/#/child/team","mode":"prefix"}]}`, 201)
		for _, name := range []string{"exact", "tie"} {
			request("POST", "/api/accounts", `{"account":"`+name+`","secret":"MY======","rules":[{"url":"https://route.example/#/child/login","mode":"exact"}]}`, 201)
		}
		for _, tc := range []struct {
			route string
			ids   []float64
		}{
			{"/#/child/login", []float64{5, 6}},
			{"/#/child/team/sign-in", []float64{4}},
			{"/#/child/sign-in", []float64{3}},
			{"/#/childish/login", []float64{2}},
			{"/other#/child/login", []float64{2}},
			{"/child/login", []float64{2}},
		} {
			page := `"page":"https://route.example` + tc.route + `"`
			got := request("POST", matches, `{`+page+`}`, 200)
			var ids []float64
			for _, row := range got["accounts"].([]any) {
				ids = append(ids, row.(map[string]any)["id"].(float64))
			}
			if !reflect.DeepEqual(ids, tc.ids) {
				t.Fatal(tc.route, ids)
			}
		}
		request("POST", matches, `{"page":"https://route.example/#/child/login?private=1"}`, 400)
		request("POST", matches, `{"page":"https://route.example/#/child%2Flogin"}`, 400)
		request("POST", codes, `{"id":2,"page":"https://route.example/#/child/login"}`, 404)
		request("POST", codes, `{"id":5,"page":"https://route.example/#/child/login"}`, 200)
		request("POST", codes, `{"id":5,"page":"https://route.example/#/unrelated"}`, 404)
		request("POST", codes, `{"id":2,"origin":"https://route.example"}`, 404)
		request("PATCH", "/api/accounts/3", `{"origins":["https://route.example"]}`, 400)
		if got := request("GET", lists+"https://route.example", "", 200); len(got["accounts"].([]any)) != 0 {
			t.Fatal(got)
		}
		request("POST", "/api/accounts", `{"uri":"otpauth://totp/Example:backup?secret=MZXQ&algorithm=SHA512&digits=8&period=45","rules":[{"url":"https://backup.example/app#/login","mode":"exact"},{"url":"https://backup.example/app#/child/","mode":"prefix"}]}`, 201)
		backup := request("POST", "/api/export", `{"ids":[7,2],"format":"tools"}`, 200)["backup"]
		file, err := json.Marshal(backup)
		if err != nil {
			t.Fatal(err)
		}
		fileArg, err := json.Marshal(string(file))
		if err != nil {
			t.Fatal(err)
		}
		input := `{"backup":` + string(fileArg)
		request("PATCH", "/api/accounts/7", `{"rules":[{"url":"https://local.example","mode":"site"}]}`, 200)
		rows := request("POST", "/api/import/preview", input+`}`, 200)["candidates"].([]any)
		row := rows[0].(map[string]any)
		preview, err := json.Marshal(rows)
		if err != nil || row["status"] != "duplicate" || row["canMerge"] != true || len(row["rules"].([]any)) != 2 || strings.Contains(string(preview), "MZXQ") {
			t.Fatal("incorrect or sensitive import preview")
		}
		request("POST", "/api/import", input+`,"selections":[{"index":0}]}`, 200)
		request("POST", codes, `{"id":7,"page":"https://backup.example/app#/login"}`, 404)
		if got := request("POST", "/api/import", input+`,"selections":[{"index":0,"mergeRules":true}]}`, 200); got["merged"] != float64(1) {
			t.Fatal(got)
		}
		request("POST", codes, `{"id":7,"page":"https://backup.example/app#/login"}`, 200)
		request("POST", codes, `{"id":7,"page":"https://local.example/"}`, 200)
		if got := request("POST", "/api/import", input+`,"selections":[{"index":0,"mergeRules":true}]}`, 200); got["merged"] != float64(0) {
			t.Fatal(got)
		}
		request("DELETE", "/api/accounts/7", "", 200)
		request("POST", "/api/import", input+`,"selections":[{"index":0,"mergeRules":true}]}`, 400)
		request("POST", "/api/import", input+`,"selections":[{"index":0}]}`, 200)
		restored := request("POST", "/api/export", `{"ids":[8,2],"format":"tools"}`, 200)["backup"]
		if !reflect.DeepEqual(restored, backup) {
			t.Fatal("backup round trip did not preserve account attributes and rules")
		}
		request("POST", "/api/import/preview", `{"backup":"{\"format\":\"tools-totp-backup\",\"version\":2,\"accounts\":[]}"}`, 400)
		request("GET", "/api/session", "", 200)
		time.Sleep(time.Until(issued.Add(7 * 24 * time.Hour)))
		request("GET", lists+site, "", 401)
		request("POST", matches, `{"page":"https://route.example/"}`, 401)
		request("POST", codes, selected, 401)
	})
}
