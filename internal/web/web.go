package web

import "embed"

// Page is the single embedded HTML document served at the root path.
//
//go:embed index.html
var Page []byte

// Vendor holds the third-party browser files the page loads, under vendor/.
//
//go:embed vendor/dagre
var Vendor embed.FS
