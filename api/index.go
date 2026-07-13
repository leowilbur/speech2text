// Package api is the Vercel serverless entrypoint; all routes are rewritten here.
package api

import (
	"net/http"

	"google-assistant-v2/internal/handler"
)

var app = handler.Router()

// Handler is the exported Vercel function.
func Handler(w http.ResponseWriter, r *http.Request) {
	app.ServeHTTP(w, r)
}
