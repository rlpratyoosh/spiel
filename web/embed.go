package web

import "embed"

//go:embed index.html favicon.svg og/*.png css/* js/* js/components/* games/*
var FS embed.FS
