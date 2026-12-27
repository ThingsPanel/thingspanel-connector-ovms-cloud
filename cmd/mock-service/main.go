package main

import (
	"encoding/json"
	"log"
	"net/http"
	"time"
)

func main() {
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			w.WriteHeader(405)
			return
		}
		if r.URL.Path == "/api/cookie" {
			if r.URL.Query().Get("username") != "owner" || r.URL.Query().Get("password") != "lab-ovms-token" {
				w.WriteHeader(403)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "ovmsapisession", Value: "synthetic", Path: "/api/", Secure: true})
			w.Write([]byte("Login ok"))
			return
		}
		if _, e := r.Cookie("ovmsapisession"); e != nil {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/api/vehicles":
			json.NewEncoder(w).Encode([]map[string]any{{"id": "LABCAR"}})
		case "/api/status/LABCAR":
			json.NewEncoder(w).Encode(map[string]any{"soc": "0", "estimatedrange": "100", "units": "M", "m_msgage_s": 0, "m_msgtime_s": time.Now().UTC().Format("2006-01-02 15:04:05")})
		default:
			w.WriteHeader(405)
		}
	})
	log.Fatal(http.ListenAndServeTLS("0.0.0.0:18081", "/fixture/server.crt", "/fixture/server.key", nil))
}
