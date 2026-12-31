package api

import (
	"encoding/json"
	"net/http"
)

type problem struct {
	Type      string `json:"type"`
	Title     string `json:"title"`
	Status    int    `json:"status"`
	Detail    string `json:"detail,omitempty"`
	RequestID string `json:"request_id,omitempty"`
	// Errors has a code for each field that cannot be used.
	Errors map[string]string `json:"errors,omitempty"`
}

func writeProblem(w http.ResponseWriter, r *http.Request, status int, detail string) {
	sendProblem(w, r, problem{Status: status, Detail: detail})
}

// writeInvalid answers 422 with a code for each field that cannot be used.
func writeInvalid(w http.ResponseWriter, r *http.Request, fields map[string]string) {
	sendProblem(w, r, problem{Status: http.StatusUnprocessableEntity, Detail: "Some fields cannot be used.", Errors: fields})
}

func sendProblem(w http.ResponseWriter, r *http.Request, p problem) {
	p.Type, p.Title, p.RequestID = "about:blank", http.StatusText(p.Status), w.Header().Get("X-Request-ID")
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(p.Status)
	if r.Method != http.MethodHead {
		_ = json.NewEncoder(w).Encode(p)
	}
}
