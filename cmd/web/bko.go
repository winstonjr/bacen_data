package main

import (
	"crypto/subtle"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	appcontroller "bacen/features/bacen_app/adapter/input/controller"
	appinput "bacen/features/bacen_app/port/input"
	"bacen/features/common"
	commonview "bacen/features/common/view"
)

// bkoGuard puts every /bko route behind a signed-in back-office operator
// (docs/specs/bko_acesso.md §3.2–§3.4, §3.6, K-D2). Requests outside /bko pass
// through untouched; features keep registering their routes on the mux.
func bkoGuard(next http.Handler, auth appinput.Auth, ops appinput.Operators) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bko" && !strings.HasPrefix(r.URL.Path, "/bko/") {
			next.ServeHTTP(w, r)
			return
		}
		ctx := r.Context()
		has, err := ops.HasOperator(ctx)
		if err != nil {
			bkoFail(w, r, err)
			return
		}
		if !has {
			bkoForbidden(w, r, true)
			return
		}
		var v *appinput.Viewer
		if c, err := r.Cookie(appcontroller.SessionCookie); err == nil && c.Value != "" {
			if v, _, err = auth.Viewer(ctx, c.Value); err != nil {
				bkoFail(w, r, err)
				return
			}
		}
		if v == nil {
			signIn := "/app/entrar?next=" + url.QueryEscape(r.URL.RequestURI())
			switch {
			case r.Header.Get("HX-Request") == "true":
				w.Header().Set("HX-Redirect", signIn)
				http.Error(w, "sessão expirada", http.StatusUnauthorized)
			case r.Method == http.MethodGet || r.Method == http.MethodHead:
				http.Redirect(w, r, signIn, http.StatusSeeOther)
			default:
				http.Error(w, "sessão expirada", http.StatusUnauthorized)
			}
			return
		}
		if !v.Bko {
			bkoForbidden(w, r, false)
			return
		}
		post := r.Method == http.MethodPost
		if post {
			_ = r.ParseForm()
			token := r.Header.Get("X-CSRF-Token")
			if token == "" {
				token = r.PostForm.Get("csrf")
			}
			if subtle.ConstantTimeCompare([]byte(token), []byte(v.CSRF)) != 1 {
				http.Error(w, "formulário inválido", http.StatusForbidden)
				return
			}
		}
		note := &common.AuditNote{}
		ctx = commonview.WithOperator(ctx, &commonview.Operator{AccountID: v.AccountID, Name: v.Name, CSRF: v.CSRF})
		ctx = common.WithAuditNote(ctx, note)
		r = r.WithContext(ctx)
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		if post && sw.status < 400 && !note.Skip {
			object := note.Object
			if object == "" {
				object = r.PathValue("id")
			}
			if object == "" {
				object = r.PathValue("slug")
			}
			action := r.Pattern
			if action == "" {
				action = r.Method + " " + r.URL.Path
			}
			if err := ops.RecordBkoAction(ctx, v.AccountID, action, object); err != nil {
				slog.Error("bko: audit", "action", action, "err", err)
			}
		}
	})
}

func bkoForbidden(w http.ResponseWriter, r *http.Request, noOperator bool) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	if err := commonview.BkoForbidden(noOperator).Render(r.Context(), w); err != nil {
		slog.Error("bko: render", "err", err)
	}
}

func bkoFail(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("bko: guard", "path", r.URL.Path, "err", err)
	http.Error(w, "erro interno", http.StatusInternalServerError)
}

// statusWriter remembers the status code a handler wrote.
type statusWriter struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (s *statusWriter) WriteHeader(code int) {
	if !s.wrote {
		s.status, s.wrote = code, true
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusWriter) Write(b []byte) (int, error) {
	s.wrote = true
	return s.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }
