package response

import (
	"encoding/json"
	"fmt"
	"net/http"
)

type ErrorResponse struct {
	Error   string `json:"error"`
	Message string `json:"message"`
	Details string `json:"details,omitempty"`
}

func NewErrorResponse(errorType, message, details string) *ErrorResponse {
	return &ErrorResponse{
		Error:   errorType,
		Message: message,
		Details: details,
	}
}

func (e *ErrorResponse) JSON() []byte {
	data, err := json.Marshal(e)
	if err != nil {
		fallback := fmt.Sprintf(`{"error":"internal_error","message":"failed to marshal error response","details":%q}`, err.Error())
		return []byte(fallback)
	}
	return data
}

func (e *ErrorResponse) Write(w http.ResponseWriter, statusCode int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_, _ = w.Write(e.JSON())
}
