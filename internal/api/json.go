package api

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"slices"
	"strings"
)

// byMethod sends a request to the handler for its method and answers 405 for
// any other. A GET handler also answers HEAD.
func byMethod(handlers map[string]http.HandlerFunc) http.HandlerFunc {
	var allow []string
	for method := range handlers {
		allow = append(allow, method)
		if method == http.MethodGet {
			allow = append(allow, http.MethodHead)
		}
	}
	slices.Sort(allow)
	allowed := strings.Join(allow, ", ")
	return func(w http.ResponseWriter, r *http.Request) {
		method := r.Method
		if method == http.MethodHead {
			method = http.MethodGet
		}
		handler := handlers[method]
		if handler == nil {
			w.Header().Set("Allow", allowed)
			writeProblem(w, r, http.StatusMethodNotAllowed, "This route accepts "+allowed+".")
			return
		}
		handler(w, r)
	}
}

// readJSON reads the request body into value, or answers with a problem and
// returns false. The problem never repeats the body, which may hold a password.
func readJSON(w http.ResponseWriter, r *http.Request, value any) bool {
	if kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || kind != "application/json" {
		writeProblem(w, r, http.StatusUnsupportedMediaType, "Send the request as application/json.")
		return false
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields() // a misspelt field is an error, not a silent default
	err := decoder.Decode(value)
	if err == nil {
		if _, err = decoder.Token(); errors.Is(err, io.EOF) {
			return true
		}
		if err == nil {
			err = errors.New("more than one JSON value")
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeProblem(w, r, http.StatusRequestEntityTooLarge, "The request body exceeds the configured limit.")
		return false
	}
	writeProblem(w, r, http.StatusBadRequest, "The request body is not the JSON this route expects.")
	return false
}

// writeFailure answers 500 and logs the cause, which the client never sees.
func writeFailure(w http.ResponseWriter, r *http.Request, logger *slog.Logger, err error) {
	logger.Error("request failed", "request_id", RequestID(r.Context()), "error", err)
	writeProblem(w, r, http.StatusInternalServerError, "The request could not be completed.")
}
