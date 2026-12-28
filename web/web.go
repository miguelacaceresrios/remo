// Package web lleva la ventana de Remo dentro del ejecutable.
package web

import "embed"

//go:embed index.html app.js style.css favicon.svg anton.woff2
var Files embed.FS
