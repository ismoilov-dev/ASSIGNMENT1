package httpapi

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed docs/swagger.html docs/openapi.yaml
var swaggerFiles embed.FS

func SwaggerHandler() http.Handler {
	docs, err := fs.Sub(swaggerFiles, "docs")
	if err != nil {
		panic(err)
	}
	files := http.FileServer(http.FS(docs))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/swagger/")
		if path == "" || path == "/" {
			r.URL.Path = "/swagger.html"
		} else {
			r.URL.Path = "/" + path
		}
		files.ServeHTTP(w, r)
	})
}
