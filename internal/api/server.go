// Package api — HTTP-интерфейс журнала ТО.
package api

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/ckr0n/garage-log/internal/store"
)

// Server держит Store и настройки.
type Server struct {
	st      *store.Store
	token   string
	log     *slog.Logger
	maxBody int64
}

// New собирает HTTP-сервер.
func New(st *store.Store, token string, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	return &Server{st: st, token: token, log: log, maxBody: 1 << 20}
}

// Handler возвращает роутер со всеми маршрутами.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.health)

	mux.Handle("GET /v1/vehicles", s.auth(s.listVehicles))
	mux.Handle("POST /v1/vehicles", s.auth(s.createVehicle))
	mux.Handle("GET /v1/vehicles/{id}", s.auth(s.getVehicle))
	mux.Handle("PUT /v1/vehicles/{id}", s.auth(s.replaceVehicle))
	mux.Handle("GET /v1/vehicles/{id}/visits", s.auth(s.listVisits))
	mux.Handle("POST /v1/vehicles/{id}/visits", s.auth(s.createVisit))
	mux.Handle("GET /v1/vehicles/{id}/summary", s.auth(s.summary))
	mux.Handle("GET /v1/vehicles/{id}/due", s.auth(s.due))
	mux.Handle("GET /v1/vehicles/{id}/rules", s.auth(s.listRules))
	mux.Handle("POST /v1/vehicles/{id}/rules", s.auth(s.createRule))
	mux.Handle("GET /v1/vehicles/{id}/deferred", s.auth(s.listDeferred))
	mux.Handle("POST /v1/vehicles/{id}/deferred", s.auth(s.createDeferred))
	mux.Handle("GET /v1/vehicles/{id}/parts/life", s.auth(s.partLife))
	mux.Handle("GET /v1/vehicles/{id}/export.csv", s.auth(s.exportCSV))
	mux.Handle("POST /v1/vehicles/{id}/odometer", s.auth(s.addOdometer))
	mux.Handle("GET /v1/vehicles/{id}/fluids", s.auth(s.listFluids))
	mux.Handle("POST /v1/vehicles/{id}/fluids", s.auth(s.addFluid))
	mux.Handle("GET /v1/vehicles/{id}/attachments", s.auth(s.listVehicleAttachments))
	mux.Handle("POST /v1/vehicles/{id}/attachments", s.auth(s.addAttachment))
	mux.Handle("GET /v1/visits/{id}", s.auth(s.getVisit))
	mux.Handle("PATCH /v1/visits/{id}", s.auth(s.patchVisit))
	mux.Handle("DELETE /v1/visits/{id}", s.auth(s.deleteVisit))
	mux.Handle("POST /v1/visits/{id}/works", s.auth(s.addWork))
	mux.Handle("POST /v1/visits/{id}/parts", s.auth(s.addPart))
	mux.Handle("PUT /v1/visits/{id}/order", s.auth(s.reorderVisit))
	mux.Handle("PATCH /v1/works/{id}", s.auth(s.patchWork))
	mux.Handle("DELETE /v1/works/{id}", s.auth(s.deleteWork))
	mux.Handle("PATCH /v1/parts/{id}", s.auth(s.patchPart))
	mux.Handle("DELETE /v1/parts/{id}", s.auth(s.deletePart))
	mux.Handle("GET /v1/visits/{id}/attachments", s.auth(s.listVisitAttachments))
	mux.Handle("POST /v1/visits/{id}/attachments", s.auth(s.addVisitAttachment))
	mux.Handle("PATCH /v1/deferred/{id}", s.auth(s.patchDeferred))
	mux.Handle("PATCH /v1/rules/{id}", s.auth(s.patchRule))
	mux.Handle("DELETE /v1/odometer/{id}", s.auth(s.deleteOdometer))
	mux.Handle("DELETE /v1/fluids/{id}", s.auth(s.deleteFluid))
	mux.Handle("GET /v1/shops", s.auth(s.listShops))
	mux.Handle("POST /v1/shops", s.auth(s.createShop))

	return s.recoverer(s.logRequests(mux))
}

// auth проверяет Bearer-токен.
func (s *Server) auth(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.token == "" {
			s.fail(w, http.StatusInternalServerError, "сервер без токена: авторизация не настроена")
			return
		}
		h := r.Header.Get("Authorization")
		got := strings.TrimSpace(strings.TrimPrefix(h, "Bearer"))
		if len(got) != len(s.token) || subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="garage-log"`)
			s.fail(w, http.StatusUnauthorized, "нужен заголовок Authorization: Bearer <токен>")
			return
		}
		next(w, r)
	})
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.log.Debug("request", "method", r.Method, "path", r.URL.Path, "remote", r.RemoteAddr)
		next.ServeHTTP(w, r)
	})
}

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				s.log.Error("panic", "err", rec, "path", r.URL.Path)
				s.fail(w, http.StatusInternalServerError, "внутренняя ошибка")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	s.ok(w, map[string]string{"status": "ok"})
}

// --- помощники ---

func (s *Server) ok(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		s.log.Error("encode response", "err", err)
	}
}

func (s *Server) created(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) fail(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func (s *Server) err(w http.ResponseWriter, err error) {
	var ve *store.ValidationError
	switch {
	case errors.Is(err, store.ErrNotFound):
		s.fail(w, http.StatusNotFound, "не найдено")
	case errors.As(err, &ve):
		s.fail(w, http.StatusBadRequest, ve.Msg)
	default:
		s.log.Error("internal error", "err", err)
		s.fail(w, http.StatusInternalServerError, "внутренняя ошибка")
	}
}

func (s *Server) decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, s.maxBody)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			s.fail(w, http.StatusBadRequest, "пустое тело запроса")
		} else {
			s.fail(w, http.StatusBadRequest, "некорректный JSON: "+err.Error())
		}
		return false
	}
	return true
}

func pathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	raw := r.PathValue(name)
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "некорректный id: " + raw})
		return 0, false
	}
	return id, true
}

func parsePositive(raw string) (int, error) {
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0, errors.New("ожидалось положительное число")
	}
	return n, nil
}
