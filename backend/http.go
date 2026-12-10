package main

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"tools/internal/auth"
	"tools/internal/vault"
)

const sessionCookie = "tools_session"

type application struct {
	store    *vault.Store
	sessions *auth.Manager
	secure   bool
	ipClient *http.Client
	ipNow    func() time.Time
	ipState  ipState
}
type object = map[string]any

func jsonReply(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func failure(w http.ResponseWriter, status int, message string) {
	jsonReply(w, status, object{"error": message})
}
func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	return decodeLimited(w, r, target, 1<<20)
}
func decodeLimited(w http.ResponseWriter, r *http.Request, target any, limit int64) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil || d.Decode(new(any)) != io.EOF {
		failure(w, 400, "请求数据无效或过大")
		return false
	}
	return true
}
func stored(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, vault.ErrDuplicate):
		failure(w, 409, "此验证条目已存在")
	case errors.Is(err, vault.ErrNotFound):
		failure(w, 404, "此验证条目已不存在")
	case errors.Is(err, vault.ErrInvalid):
		failure(w, 400, err.Error())
	default:
		failure(w, 500, "数据库操作失败")
	}
	return false
}
func token(r *http.Request) string {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	return c.Value
}
func (a *application) cookie(w http.ResponseWriter, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: value, Path: "/", MaxAge: age, HttpOnly: true, Secure: a.secure, SameSite: http.SameSiteStrictMode})
}

func (a *application) routes(assets fs.FS) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/ip", a.lookupIP)
	mux.HandleFunc("POST /api/mnemonics/setup", a.setupMnemonics)
	mux.HandleFunc("POST /api/mnemonics/pin", a.migrateMnemonicPIN)
	mux.HandleFunc("GET /api/mnemonics", a.listMnemonics)
	mux.HandleFunc("GET /api/mnemonics/{id}", a.getMnemonic)
	mux.HandleFunc("POST /api/mnemonics", a.addMnemonic)
	mux.HandleFunc("DELETE /api/mnemonics/{id}", a.deleteMnemonic)
	mux.HandleFunc("POST /api/mnemonics/delete", a.deleteMnemonics)
	mux.HandleFunc("GET /api/session", func(w http.ResponseWriter, r *http.Request) {
		expiry := a.sessions.ExpiresAt(token(r))
		if expiry.IsZero() {
			jsonReply(w, 200, object{"authenticated": false})
			return
		}
		jsonReply(w, 200, object{"authenticated": true, "expiresAt": expiry.UnixMilli(), "serverTime": time.Now().UnixMilli()})
	})
	mux.HandleFunc("POST /api/login", a.login)
	mux.HandleFunc("POST /api/logout", func(w http.ResponseWriter, r *http.Request) {
		a.sessions.Revoke(token(r))
		a.cookie(w, "", -1)
		jsonReply(w, 200, object{})
	})
	mux.HandleFunc("GET /api/autofill/accounts", func(w http.ResponseWriter, r *http.Request) {
		origins := r.URL.Query()["origin"]
		if len(origins) != 1 {
			failure(w, 400, "需要一个来源")
			return
		}
		accounts, err := a.store.AutofillAccounts(origins[0])
		if stored(w, err) {
			a.autofillReply(w, r, object{"accounts": accounts})
		}
	})
	mux.HandleFunc("POST /api/autofill/matches", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Page string `json:"page"`
		}
		if !decode(w, r, &in) {
			return
		}
		accounts, err := a.store.AutofillPageAccounts(in.Page)
		if stored(w, err) {
			a.autofillReply(w, r, object{"accounts": accounts})
		}
	})
	mux.HandleFunc("POST /api/autofill/code", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID     int64  `json:"id"`
			Origin string `json:"origin"`
			Page   string `json:"page"`
		}
		if !decode(w, r, &in) {
			return
		}
		var code vault.AutofillCode
		var err error
		if in.Page == "" {
			code, err = a.store.AutofillCode(in.ID, in.Origin, time.Now())
		} else if in.Origin != "" {
			failure(w, 400, "请仅提供一个网址")
			return
		} else {
			code, err = a.store.AutofillPageCode(in.ID, in.Page, time.Now())
		}
		if stored(w, err) {
			a.autofillReply(w, r, code)
		}
	})
	mux.HandleFunc("GET /api/accounts", func(w http.ResponseWriter, _ *http.Request) {
		now := time.Now()
		rows, err := a.store.List(now)
		if stored(w, err) {
			if rows == nil {
				rows = []vault.Entry{}
			}
			jsonReply(w, 200, object{"accounts": rows, "serverTime": now.Unix()})
		}
	})
	mux.HandleFunc("POST /api/accounts", func(w http.ResponseWriter, r *http.Request) {
		var in vault.Input
		if decode(w, r, &in) && stored(w, a.store.Add(in)) {
			jsonReply(w, 201, object{})
		}
	})
	mux.HandleFunc("PATCH /api/accounts/{id}", a.changeAccount)
	mux.HandleFunc("DELETE /api/accounts/{id}", a.changeAccount)
	mux.HandleFunc("POST /api/export", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			IDs    []int64 `json:"ids"`
			Format string  `json:"format"`
		}
		if !decode(w, r, &in) {
			return
		}
		if in.Format == "tools" {
			file, err := a.store.ExportBackup(in.IDs)
			if stored(w, err) {
				a.autofillReply(w, r, object{"backup": file})
			}
			return
		}
		pages, err := a.store.Export(in.IDs, in.Format)
		if !stored(w, err) {
			return
		}
		if !a.sessions.Valid(token(r)) {
			failure(w, 401, "请重新登录")
			return
		}
		jsonReply(w, 200, object{"pages": pages})
	})
	mux.HandleFunc("POST /api/import/preview", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			URIs   []string `json:"uris"`
			Backup *string  `json:"backup"`
		}
		if !decodeLimited(w, r, &in, 3*vault.MaxBackupBytes) {
			return
		}
		if in.Backup != nil {
			if in.URIs != nil {
				failure(w, 400, "请仅选择一种导入格式")
				return
			}
			rows, err := a.store.PreviewBackup(*in.Backup)
			if stored(w, err) {
				a.autofillReply(w, r, object{"candidates": rows})
			}
			return
		}
		rows, err := a.store.Preview(in.URIs)
		if stored(w, err) {
			jsonReply(w, 200, object{"candidates": rows})
		}
	})
	mux.HandleFunc("POST /api/import", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			URIs       []string          `json:"uris"`
			Backup     *string           `json:"backup"`
			Selections []vault.Selection `json:"selections"`
		}
		if !decodeLimited(w, r, &in, 3*vault.MaxBackupBytes) {
			return
		}
		if in.Backup != nil {
			if in.URIs != nil {
				failure(w, 400, "请仅选择一种导入格式")
				return
			}
			result, err := a.store.ImportBackup(*in.Backup, in.Selections)
			if stored(w, err) {
				jsonReply(w, 200, result)
			}
			return
		}
		n, err := a.store.Import(in.URIs, in.Selections)
		if stored(w, err) {
			jsonReply(w, 200, object{"imported": n})
		}
	})
	mux.HandleFunc("GET /api/", func(w http.ResponseWriter, _ *http.Request) { failure(w, 404, "接口不存在") })
	files := http.FileServer(http.FS(assets))
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			info, err := fs.Stat(assets, strings.TrimPrefix(r.URL.Path, "/"))
			if err != nil || info.IsDir() {
				http.NotFound(w, r)
				return
			}
		}
		files.ServeHTTP(w, r)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; worker-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' blob: data:; connect-src 'self' https://4.ident.me https://6.ident.me https://api-ipv4.ip.sb https://api-ipv6.ip.sb; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
			if r.Method != "GET" && r.Method != "HEAD" {
				origin := r.Header.Get("Origin")
				if origin != "" {
					u, err := url.Parse(origin)
					if err != nil || (u.Scheme != "https" && u.Scheme != "http") || !strings.EqualFold(u.Host, r.Host) {
						failure(w, 403, "来源校验失败")
						return
					}
				}
				if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
					failure(w, 403, "来源校验失败")
					return
				}
				if r.Method != "DELETE" {
					typ, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
					if typ != "application/json" {
						failure(w, 415, "需要 JSON 请求")
						return
					}
				}
			}
			if r.URL.Path != "/api/login" && r.URL.Path != "/api/session" && r.URL.Path != "/api/logout" && !a.sessions.Valid(token(r)) {
				failure(w, 401, "请重新登录")
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}
func (a *application) autofillReply(w http.ResponseWriter, r *http.Request, value any) {
	if !a.sessions.Valid(token(r)) {
		failure(w, 401, "请重新登录")
		return
	}
	jsonReply(w, 200, value)
}

func (a *application) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !a.sessions.AllowLogin() {
		failure(w, 429, "尝试过于频繁，请稍后再试")
		return
	}
	t, ok := a.sessions.Login(in.Username, in.Password)
	if !ok {
		failure(w, 401, "账号或密码不正确")
		return
	}
	a.sessions.Revoke(token(r))
	a.cookie(w, t, int(auth.Lifetime.Seconds()))
	jsonReply(w, 200, object{})
}
func (a *application) changeAccount(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		failure(w, 400, "账号编号无效")
		return
	}
	if r.Method == "DELETE" {
		err = a.store.Delete(id)
	} else {
		var in vault.AccountPatch
		if !decode(w, r, &in) {
			return
		}
		err = a.store.Patch(id, in)
	}
	if stored(w, err) {
		jsonReply(w, 200, object{})
	}
}
