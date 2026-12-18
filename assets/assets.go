// Package assets holds the embedded Cyberman icon artwork.
package assets

import _ "embed"

// IconJPG is Joseph's Cyberman icon (v1.8.0): head crop, no text,
// embedded so the header/sidebar logo and favicon work offline.
//
//go:embed icon.jpg
var IconJPG []byte

//go:embed favicon.png
var FaviconPNG []byte
