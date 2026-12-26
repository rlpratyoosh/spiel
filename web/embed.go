package web

import "embed"

//go:embed index.html favicon.svg css/* js/* js/components/* games/*
var FS embed.FS
