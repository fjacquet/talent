// Package web holds the built interface, so the server ships as one binary.
package web

import "embed"

// Dist is the Vite build under dist/. It only holds .gitkeep until `npm run build` has run.
//
//go:embed all:dist
var Dist embed.FS
