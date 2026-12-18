package web

import (
	"embed"
	"io/fs"
)

// Dist holds the built web app. The all: prefix keeps the tracked .gitkeep so the embed compiles on a fresh clone.
//
//go:embed all:dist
var Dist embed.FS

// UI is the built web app rooted at its index.html and hashed assets.
var UI, _ = fs.Sub(Dist, "dist")

// Vendor holds the third-party browser files the page loads, under vendor/.
//
//go:embed vendor/dagre
var Vendor embed.FS
