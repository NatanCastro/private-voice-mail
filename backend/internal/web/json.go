package web

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

func WriteJSON(w http.ResponseWriter, status int, value any) {
	response, err := json.Marshal(value)
	if err != nil {
		slog.Error("ERROR: Failed to create response JSON", slog.String("error", err.Error()))
		http.Error(w, "Something went wrong", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	// Every answer is about the account that is signed in
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	w.Write(response)
}
