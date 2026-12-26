// Package web holds the built interface, so the server ships as one binary.
package web

import "embed"

// Dist is the Vite build under dist/. It only holds .gitkeep until `npm run build` has run.
// Keep web/public/.gitkeep: Vite empties dist/, and that copy is what restores dist/.gitkeep.
//
//go:embed all:dist
var Dist embed.FS
