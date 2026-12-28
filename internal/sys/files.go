package sys

import (
	"cmp"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"smartiot/internal/model"
	"smartiot/internal/web"
)

// Files stores uploads on disk.
type Files struct{ s *Service }

const maxUpload = 200 << 20

var allowedExt = map[string]bool{}

func init() {
	for _, e := range strings.Fields(".png .jpg .jpeg .gif .webp .svg .ico .bmp .pdf .doc .docx .xls .xlsx .ppt .pptx .txt .md .csv .json .zip .rar .7z .gz .tar .bin .hex .img " +
		".mp4 .flv .mp3 .wav .amr .aac .glb .gltf .dwg .html .htm .xml .yaml .yml .log .pem .crt") {
		allowedExt[e] = true
	}
}

func (f *Files) root() string { return filepath.Join(f.s.App.Conf.Data, "files") }

// Local returns the path of a file on disk; the stored path never leaves the data directory.
func (f *Files) local(p string) string {
	return filepath.Join(f.root(), filepath.FromSlash(path.Clean("/"+p)))
}

// Save stores a file and returns its record.
func (f *Files) Save(b model.Base, name string, public bool, r io.Reader, size int64) (*model.File, error) {
	name = web.Cut(filepath.Base(strings.ReplaceAll(name, "\\", "/")), 200)
	ext := strings.ToLower(filepath.Ext(name))
	if !allowedExt[ext] {
		return nil, web.Bad("不支持这种文件：%s", ext)
	}
	b.ID = 0
	x := &model.File{Base: b, Name: name, Public: public, Mime: mime.TypeByExtension(ext), Store: "local",
		Path: fmt.Sprintf("%d/%s/%s%s", b.TenantID, time.Now().Format("200601"), web.NewToken(12), ext)}
	h := sha256.New()
	in := io.TeeReader(io.LimitReader(r, maxUpload+1), h)
	p := f.local(x.Path)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return nil, err
	}
	w, err := os.Create(p)
	if err != nil {
		return nil, err
	}
	x.Size, err = io.Copy(w, in)
	if err = errors.Join(err, w.Close()); err != nil {
		return nil, errors.Join(err, os.Remove(p))
	}
	x.Hash = hex.EncodeToString(h.Sum(nil))
	if x.Size > maxUpload {
		f.drop(x)
		return nil, web.Bad("文件不能超过 %d MB", maxUpload>>20)
	}
	if err := f.s.App.DB.Create(x).Error; err != nil {
		f.drop(x)
		return nil, err
	}
	return x, nil
}

func (f *Files) drop(x *model.File) {
	if err := os.Remove(f.local(x.Path)); err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("file not removed", "path", x.Path, "err", err)
	}
}

// Open returns the content of a stored file.
func (f *Files) Open(x *model.File) (io.ReadSeekCloser, error) { return os.Open(f.local(x.Path)) }

// URL is the link of a file. Its signature lets browsers load images without a header; it cannot be guessed from the id.
func (f *Files) URL(x *model.File) string {
	return fmt.Sprintf("/api/files/%d/%s%s", x.ID, f.sign(x.ID, x.Path), strings.ToLower(filepath.Ext(x.Name)))
}

func (f *Files) sign(id int64, p string) string {
	m := hmac.New(sha256.New, []byte(f.s.App.Conf.Secret))
	fmt.Fprintf(m, "file\n%d\n%s", id, p)
	return hex.EncodeToString(m.Sum(nil))[:32]
}

func (f *Files) upload(c *web.Ctx) (any, error) {
	c.R.Body = http.MaxBytesReader(c.W, c.R.Body, maxUpload+1<<20)
	src, head, err := c.R.FormFile("file")
	if err != nil {
		return nil, web.Bad("请选择文件，大小不超过 %d MB", maxUpload>>20)
	}
	defer src.Close()
	b := model.Base{TenantID: c.User.TenantID, DeptID: c.User.DeptID, CreatedBy: c.User.Username, UpdatedBy: c.User.Username}
	x, err := f.Save(b, head.Filename, c.Q("public") == "true", src, head.Size)
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": x.ID, "name": x.Name, "size": x.Size, "sha256": x.Hash, "url": f.URL(x)}, nil
}

func (f *Files) download(c *web.Ctx) (any, error) {
	var x model.File
	if err := c.DB().First(&x, c.ID()).Error; err != nil {
		return nil, err
	}
	got, _, _ := strings.Cut(c.R.PathValue("name"), ".")
	if !hmac.Equal([]byte(got), []byte(f.sign(x.ID, x.Path))) {
		return nil, web.ErrNotFound
	}
	r, err := f.Open(&x)
	if err != nil {
		return nil, web.Err(404, "文件不在了")
	}
	defer r.Close()
	h := c.W.Header()
	disp := "inline"
	// Only plain media opens in the browser. SVG and everything else could carry scripts.
	if !strings.HasPrefix(x.Mime, "image/") && !strings.HasPrefix(x.Mime, "video/") && !strings.HasPrefix(x.Mime, "audio/") && x.Mime != "application/pdf" {
		disp = "attachment"
	}
	h.Set("Content-Type", cmp.Or(x.Mime, "application/octet-stream"))
	h.Set("Content-Disposition", disp+"; filename*=UTF-8''"+url.PathEscape(x.Name))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	h.Set("Cache-Control", "private, max-age=604800, immutable")
	http.ServeContent(c.W, c.R, "", x.CreatedAt, r)
	return web.Done, nil
}
