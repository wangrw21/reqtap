package ui

import (
	"embed"
	"net/http"
)

//go:embed index.html app.js style.css
var assetsFS embed.FS

// Assets 返回嵌入的 UI 静态资源文件系统，供 HTTP FileServer 使用。
func Assets() http.FileSystem {
	return http.FS(assetsFS)
}
