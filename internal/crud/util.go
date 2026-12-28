package crud

import (
	"io"
	"net/http"

	"smartiot/internal/web"
)

func limit(c *web.Ctx) io.ReadCloser { return http.MaxBytesReader(c.W, c.R.Body, 32<<20) }
