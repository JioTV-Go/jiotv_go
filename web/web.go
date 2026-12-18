package web

import "embed"

//go:embed views/*
var viewFiles embed.FS

//go:embed static/favicon.ico static/manifest.json static/icons/* static/external/* static/internal/tailwind.css static/internal/*.js
var staticFiles embed.FS

func GetViewFiles() embed.FS {
	return viewFiles
}

func GetStaticFiles() embed.FS {
	return staticFiles
}
