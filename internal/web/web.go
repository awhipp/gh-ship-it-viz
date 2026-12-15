package web

import _ "embed"

// Page is the single embedded HTML document served at the root path.
//
//go:embed index.html
var Page []byte
