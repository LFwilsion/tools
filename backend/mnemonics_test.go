package main

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"log"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"tools/internal/auth"
	"tools/internal/vault"
)

const mnemonicPath = "/api/mnemonics"
const testMnemonicID = "97d7c003-fbad-49f9-8462-be8069feef0a"

func fixture64(size int, value byte) string {
	return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{value}, size))
}
func setupFixture() object {
	return object{"mode": "pin", "salt": fixture64(16, 1), "iv": fixture64(12, 2), "ciphertext": fixture64(48, 3)}
}
func entryFixture() object {
	return object{"id": testMnemonicID, "platform": "Fixture platform", "account": "Fixture account", "count": 1, "iv": fixture64(12, 4), "ciphertext": fixture64(32, 5)}
}

func mnemonicTestHandler(t *testing.T, path string) (http.Handler, *http.Cookie) {
	t.Helper()
	s, err := vault.Open(path, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	a := application{store: s, sessions: auth.New("owner", "fixture")}
	tok, ok := a.sessions.Login("owner", "fixture")
	if !ok {
		t.Fatal("fixture login failed")
	}
	return a.routes(fstest.MapFS{}), &http.Cookie{Name: sessionCookie, Value: tok}
}
func mnemonicRequest(h http.Handler, cookie *http.Cookie, method, path string, body object) *httptest.ResponseRecorder {
	data, err := json.Marshal(body)
	if err != nil {
		panic(err)
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(data))
	r.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func mnemonicReply(t *testing.T, w *httptest.ResponseRecorder, status int, want any) {
	t.Helper()
	if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d (want %d), cache %q", w.Code, status, w.Header().Get("Cache-Control"))
	}
	if want == nil {
		return
	}
	var got, expected any
	raw, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if json.Unmarshal(raw, &expected) != nil || json.Unmarshal(w.Body.Bytes(), &got) != nil || !reflect.DeepEqual(got, expected) {
		t.Fatal("unexpected JSON response fields or values")
	}
}
func TestMnemonicAPI(t *testing.T) {
	h, c := mnemonicTestHandler(t, ":memory:")
	setup := setupFixture()
	entry := entryFixture()
	detail := mnemonicPath + "/" + testMnemonicID
	for _, v := range []struct{ method, path string }{{"GET", mnemonicPath}, {"POST", mnemonicPath}, {"GET", detail}, {"POST", mnemonicPath + "/setup"}, {"POST", mnemonicPath + "/pin"}} {
		mnemonicReply(t, mnemonicRequest(h, nil, v.method, v.path, entry), 401, object{"error": "请重新登录"})
	}
	call := func(method, path string, body object, status int, want any) {
		t.Helper()
		mnemonicReply(t, mnemonicRequest(h, c, method, path, body), status, want)
	}
	call("GET", mnemonicPath, nil, 200, object{"config": nil, "entries": []any{}})
	migration := object{"previousSalt": setup["salt"], "config": setup}
	call("POST", mnemonicPath+"/pin", migration, 409, nil)
	call("POST", mnemonicPath, entry, 409, object{"error": "请先初始化助记词配置"})
	call("POST", mnemonicPath+"/setup", setup, 201, object{})
	call("POST", mnemonicPath+"/pin", migration, 409, nil)
	otherSetup := maps.Clone(setup)
	otherSetup["salt"] = fixture64(16, 8)
	call("POST", mnemonicPath+"/setup", otherSetup, 409, object{"error": "助记词配置已存在"})
	call("POST", mnemonicPath, entry, 201, object{})
	next := maps.Clone(entry)
	next["id"] = "3b704eb4-14ca-420a-82ce-c1e488026c77"
	next["iv"] = fixture64(12, 6)
	next["account"] = "Another fixture"
	next["ciphertext"] = fixture64(48, 7)
	next["count"] = 128
	call("POST", mnemonicPath, next, 201, object{})
	replacement := maps.Clone(next)
	replacement["id"] = entry["id"]
	call("POST", mnemonicPath, replacement, 409, object{"error": "助记词条目已存在"})
	var summaries []object
	for _, in := range []object{entry, next} {
		summaries = append(summaries, object{"id": in["id"], "platform": in["platform"], "account": in["account"], "count": in["count"]})
		call("GET", mnemonicPath+"/"+in["id"].(string), nil, 200, object{"iv": in["iv"], "ciphertext": in["ciphertext"]})
	}
	call("GET", mnemonicPath, nil, 200, object{"config": setup, "entries": summaries})
	call("GET", mnemonicPath+"/40871e22-5e94-46fc-a361-bf2f0a9f0674", nil, 404, object{"error": "助记词条目不存在"})
	call("GET", mnemonicPath+"/invalid", nil, 400, object{"error": "助记词数据无效"})
	for _, method := range []string{"PUT", "PATCH"} {
		call(method, detail, entry, 405, nil)
	}
}

func TestMnemonicDeletion(t *testing.T) {
	h, c := mnemonicTestHandler(t, ":memory:")
	call := func(cookie *http.Cookie, method, path string, body object, status int) {
		t.Helper()
		mnemonicReply(t, mnemonicRequest(h, cookie, method, path, body), status, nil)
	}
	detail := mnemonicPath + "/" + testMnemonicID
	call(nil, "DELETE", detail, nil, 401)
	call(nil, "POST", mnemonicPath+"/delete", object{"ids": []string{testMnemonicID}}, 401)
	call(c, "POST", mnemonicPath+"/setup", setupFixture(), 201)
	call(c, "POST", mnemonicPath, entryFixture(), 201)
	missing := "40871e22-5e94-46fc-a361-bf2f0a9f0674"
	call(c, "POST", mnemonicPath+"/delete", object{"ids": []string{testMnemonicID, missing}}, 404)
	call(c, "GET", detail, nil, 200)
	for _, body := range []object{nil, {}, {"ids": []string{}}, {"ids": []string{"invalid"}}, {"ids": []string{strings.ToUpper(testMnemonicID)}}, {"ids": []any{1}}, {"ids": []string{testMnemonicID}, "pin": "fixture"}} {
		call(c, "POST", mnemonicPath+"/delete", body, 400)
	}
	oversized := make([]string, 129)
	for i := range oversized {
		oversized[i] = testMnemonicID
	}
	call(c, "POST", mnemonicPath+"/delete", object{"ids": oversized}, 400)
	call(c, "DELETE", mnemonicPath+"/invalid", nil, 400)
	call(c, "POST", mnemonicPath+"/delete", object{"ids": []string{testMnemonicID, testMnemonicID}}, 200)
	call(c, "GET", detail, nil, 404)
	call(c, "DELETE", detail, nil, 404)
	call(c, "POST", mnemonicPath, entryFixture(), 201)
	call(c, "DELETE", detail, nil, 200)
	mnemonicReply(t, mnemonicRequest(h, c, "GET", mnemonicPath, nil), 200, object{"config": setupFixture(), "entries": []any{}})
}

func TestMnemonicSetupRace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fixture.db")
	winner := raceMnemonicConfig(t, path, "/setup", func(config object) object { return config })
	h, c := mnemonicTestHandler(t, path)
	mnemonicReply(t, mnemonicRequest(h, c, "GET", mnemonicPath, nil), 200, object{"config": winner, "entries": []any{}})
}

func raceMnemonicConfig(t *testing.T, path, endpoint string, body func(object) object) object {
	t.Helper()
	start := make(chan struct{})
	type attempt struct {
		setup object
		reply *httptest.ResponseRecorder
	}
	results := make(chan attempt, 2)
	for i := range 2 {
		h, c := mnemonicTestHandler(t, path)
		setup := setupFixture()
		setup["salt"] = fixture64(16, byte(i+10))
		go func() {
			<-start
			results <- attempt{setup, mnemonicRequest(h, c, "POST", mnemonicPath+endpoint, body(setup))}
		}()
	}
	close(start)
	var winner object
	conflicts := 0
	for range 2 {
		result := <-results
		switch result.reply.Code {
		case 201:
			mnemonicReply(t, result.reply, 201, object{})
			winner = result.setup
		case 409:
			mnemonicReply(t, result.reply, 409, nil)
			conflicts++
		default:
			t.Fatalf("unexpected status %d", result.reply.Code)
		}
	}
	if winner == nil || conflicts != 1 {
		t.Fatal("expected one successful initialization and one conflict")
	}
	return winner
}

func TestMnemonicPINMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	legacy := object{"salt": fixture64(16, 7), "iv": fixture64(12, 8), "ciphertext": fixture64(len("tools-mnemonic-v1")+16, 9)}
	entry := entryFixture()
	summary := object{"id": entry["id"], "platform": entry["platform"], "account": entry["account"], "count": entry["count"]}
	detail := object{"iv": entry["iv"], "ciphertext": entry["ciphertext"]}
	// Start with the schema and opaque values an older client would have left on disk.
	t.Run("seed legacy database", func(t *testing.T) {
		mnemonicTestHandler(t, path)
		db, err := sql.Open("sqlite3", path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err = db.Exec(`DROP TABLE IF EXISTS mnemonic_pin_config`); err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(`INSERT INTO mnemonic_config VALUES(1,?,?,?)`, legacy["salt"], legacy["iv"], legacy["ciphertext"]); err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(`INSERT INTO mnemonic_entries VALUES(?,?,?,?,?,?)`, entry["id"], entry["platform"], entry["account"], entry["count"], entry["iv"], entry["ciphertext"]); err != nil {
			t.Fatal(err)
		}
	})
	var winner object
	t.Run("migrate once", func(t *testing.T) {
		h, c := mnemonicTestHandler(t, path)
		mnemonicReply(t, mnemonicRequest(h, c, "POST", mnemonicPath+"/setup", setupFixture()), 409, nil)
		mnemonicReply(t, mnemonicRequest(h, c, "POST", mnemonicPath+"/pin", object{"previousSalt": fixture64(16, 99), "config": setupFixture()}), 409, nil)
		mnemonicReply(t, mnemonicRequest(h, c, "GET", mnemonicPath, nil), 200, object{"config": legacy, "entries": []object{summary}})
		mnemonicReply(t, mnemonicRequest(h, c, "GET", mnemonicPath+"/"+testMnemonicID, nil), 200, detail)
		winner = raceMnemonicConfig(t, path, "/pin", func(config object) object { return object{"previousSalt": legacy["salt"], "config": config} })
	})
	h, c := mnemonicTestHandler(t, path)
	mnemonicReply(t, mnemonicRequest(h, c, "POST", mnemonicPath+"/pin", object{"previousSalt": legacy["salt"], "config": setupFixture()}), 409, nil)
	mnemonicReply(t, mnemonicRequest(h, c, "GET", mnemonicPath, nil), 200, object{"config": winner, "entries": []object{summary}})
	mnemonicReply(t, mnemonicRequest(h, c, "GET", mnemonicPath+"/"+testMnemonicID, nil), 200, detail)
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var salt, iv, ciphertext string
	if err = db.QueryRow(`SELECT salt,iv,ciphertext FROM mnemonic_config WHERE id=1`).Scan(&salt, &iv, &ciphertext); err != nil {
		t.Fatal(err)
	}
	if salt != legacy["salt"] || iv != legacy["iv"] || ciphertext != legacy["ciphertext"] {
		t.Fatal("offline legacy config changed")
	}
}

func TestMnemonicValidationAndErrorPrivacy(t *testing.T) {
	h, c := mnemonicTestHandler(t, ":memory:")
	var logs bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(old)
	const marker = "synthetic-sensitive-marker"
	reject := func(path string, in object) {
		t.Helper()
		w := mnemonicRequest(h, c, "POST", path, in)
		mnemonicReply(t, w, 400, nil)
		if strings.Contains(w.Body.String(), marker) || strings.Contains(w.Body.String(), fixture64(32, 5)) {
			t.Fatal("error reflected input")
		}
	}
	for _, v := range []struct {
		key   string
		value any
	}{{"mode", "legacy"}, {"mode", ""}, {"salt", fixture64(15, 1)}, {"iv", fixture64(13, 1)}, {"ciphertext", fixture64(47, 2)}, {"ciphertext", fixture64(49, 2)}, {"salt", strings.TrimSuffix(setupFixture()["salt"].(string), "=")}, {"salt", fixture64(16, 1) + "\n"}, {"ciphertext", marker}, {"password", marker}, {"pin", marker}} {
		in := setupFixture()
		in[v.key] = v.value
		reject(mnemonicPath+"/setup", in)
		reject(mnemonicPath+"/pin", object{"previousSalt": fixture64(16, 4), "config": in})
	}
	legacy := setupFixture()
	delete(legacy, "mode")
	legacy["ciphertext"] = fixture64(len("tools-mnemonic-v1")+16, 3)
	reject(mnemonicPath+"/setup", legacy)
	reject(mnemonicPath+"/pin", object{"config": setupFixture()})
	reject(mnemonicPath+"/pin", object{"previousSalt": fixture64(16, 4), "config": setupFixture(), "pin": marker})
	mnemonicReply(t, mnemonicRequest(h, c, "POST", mnemonicPath+"/setup", setupFixture()), 201, object{})
	for _, v := range []struct {
		key   string
		value any
	}{{"id", strings.ToUpper(testMnemonicID)}, {"id", strings.ReplaceAll(testMnemonicID, "-", "")}, {"count", 0}, {"count", 129}, {"count", 1.5}, {"iv", fixture64(11, 4)}, {"ciphertext", fixture64(15, 5)}, {"ciphertext", fixture64(256*1024+1, 5)}, {"platform", " "}, {"words", []string{marker}}, {"mnemonic", marker}, {"ciphertext", marker}} {
		in := entryFixture()
		in[v.key] = v.value
		reject(mnemonicPath, in)
	}
	in := entryFixture()
	in["ciphertext"] = fixture64(256*1024, 5)
	mnemonicReply(t, mnemonicRequest(h, c, "POST", mnemonicPath, in), 201, object{})
	if logs.Len() != 0 {
		t.Fatal("mnemonic handlers logged request activity")
	}
}
