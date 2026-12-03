package superslice

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
)

// readUpload loads a file from a reader or a path. The body is kept in memory so retries can resend it.
func readUpload(r io.Reader, filename, path string) (name string, data []byte, err error) {
	if path != "" {
		data, err = os.ReadFile(path)
		if err != nil {
			return "", nil, err
		}
		if filename == "" {
			filename = filepath.Base(path)
		}
		return filename, data, nil
	}
	if r == nil {
		return "", nil, nil
	}
	if filename == "" {
		if f, ok := r.(*os.File); ok {
			filename = filepath.Base(f.Name())
		}
	}
	data, err = io.ReadAll(r)
	return filename, data, err
}

// multipartBody builds a multipart body: a file part plus extra parts.
// A part with a content type is written with that header.
type part struct{ name, contentType, value string }

func multipartBody(filename string, data []byte, parts []part) (body []byte, contentType string, err error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if filename == "" {
		filename = "upload"
	}
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`,
		strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(filename)))
	h.Set("Content-Type", "application/octet-stream")
	fw, err := w.CreatePart(h)
	if err != nil {
		return nil, "", err
	}
	if _, err = fw.Write(data); err != nil {
		return nil, "", err
	}
	for _, p := range parts {
		ph := textproto.MIMEHeader{}
		ph.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"`, p.name))
		if p.contentType != "" {
			ph.Set("Content-Type", p.contentType)
		}
		pw, err := w.CreatePart(ph)
		if err != nil {
			return nil, "", err
		}
		if _, err = pw.Write([]byte(p.value)); err != nil {
			return nil, "", err
		}
	}
	if err = w.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), w.FormDataContentType(), nil
}
