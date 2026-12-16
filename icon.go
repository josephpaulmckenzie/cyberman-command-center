package main

import (
	_ "embed"
	"net/http"
)

// Joseph's Cyberman icon (v1.8.0): head crop, no text, embedded so the
// header/sidebar logo and favicon work offline with no extra files.
//
//go:embed icon.jpg
var iconJPG []byte

//go:embed favicon.png
var faviconPNG []byte

func handleIcon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(iconJPG)
}

func handleFavicon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(faviconPNG)
}
