package main

import "net/http"

func withRoutingErrors(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler, pattern := mux.Handler(r)
		if pattern != "" {
			// ServeMux sets path parameters before calling the matched handler.
			mux.ServeHTTP(w, r)
			return
		}

		// Only wrap the router's own responses; file downloads pass through unchanged.
		handler.ServeHTTP(&routingErrorWriter{ResponseWriter: w, request: r}, r)
	})
}

type routingErrorWriter struct {
	http.ResponseWriter
	request  *http.Request
	replaced bool
}

func (w *routingErrorWriter) WriteHeader(status int) {
	switch status {
	case http.StatusNotFound:
		w.replaced = true
		writeError(w.ResponseWriter, w.request, status, "not_found", "Маршрут не найден", "")
	case http.StatusMethodNotAllowed:
		w.replaced = true
		writeError(w.ResponseWriter, w.request, status, "method_not_allowed", "Метод не поддерживается для этого маршрута", "")
	default:
		w.ResponseWriter.WriteHeader(status)
	}
}

func (w *routingErrorWriter) Write(value []byte) (int, error) {
	if w.replaced {
		return len(value), nil
	}
	return w.ResponseWriter.Write(value)
}
