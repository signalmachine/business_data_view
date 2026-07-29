package main

import (
	"net/http"

	serverui "business_data_view/web/server"
)

// ServeServerUI delegates static file serving to the embedded web/server package.
func ServeServerUI() http.Handler {
	return serverui.Handler()
}
