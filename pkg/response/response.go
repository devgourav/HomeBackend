package response

import (
	"encoding/json"
	"net/http"
)

// Response represents a standard JSON API envelope.
type Response struct {
	Success bool   `json:"success"`
	Data    any    `json:"data,omitempty"`
	Error   string `json:"error,omitempty"`
	Message string `json:"message,omitempty"`
}

// JSON sends a JSON response with status code and payload.
func JSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// Success sends a standardized successful response.
func Success(w http.ResponseWriter, status int, data any) {
	JSON(w, status, Response{
		Success: true,
		Data:    data,
	})
}

// Message sends a standardized message response.
func Message(w http.ResponseWriter, status int, msg string) {
	JSON(w, status, Response{
		Success: true,
		Message: msg,
	})
}

// Created sends a 201 Created response.
func Created(w http.ResponseWriter, data any) {
	Success(w, http.StatusCreated, data)
}

// NoContent sends a 204 No Content response.
func NoContent(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNoContent)
}

// Error sends a standardized error response.
func Error(w http.ResponseWriter, status int, errMsg string) {
	JSON(w, status, Response{
		Success: false,
		Error:   errMsg,
	})
}
