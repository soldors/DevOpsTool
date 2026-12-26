package httpsvc

import (
	"bytes"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strings"
)

func binaryMIME(media string) bool {
	media = strings.ToLower(strings.TrimSpace(media))
	switch {
	case media == "application/pdf", media == "application/zip", media == "application/octet-stream":
		return true
	case strings.HasPrefix(media, "application/vnd."),
		strings.HasPrefix(media, "image/"),
		strings.HasPrefix(media, "audio/"),
		strings.HasPrefix(media, "video/"),
		strings.HasPrefix(media, "font/"),
		strings.HasPrefix(media, "application/font-"):
		return true
	}
	return false
}

func cleanSuggestedFilename(name string) string {
	name = strings.TrimSpace(strings.ReplaceAll(name, `\`, "/"))
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "\r\n\x00") {
		return ""
	}
	return name
}

// detectBinaryResponse 判断响应是否为二进制，并给出 MIME 与清洗后的建议文件名。
func detectBinaryResponse(contentType, contentDisp string, sample []byte) (isBinary bool, mimeName string, filename string) {
	if ct := strings.TrimSpace(contentType); ct != "" {
		if mt, _, err := mime.ParseMediaType(ct); err == nil {
			mimeName = strings.ToLower(strings.TrimSpace(mt))
		} else if i := strings.IndexByte(ct, ';'); i >= 0 {
			mimeName = strings.ToLower(strings.TrimSpace(ct[:i]))
		} else {
			mimeName = strings.ToLower(strings.TrimSpace(ct))
		}
	}
	if contentDisp != "" {
		if _, params, err := mime.ParseMediaType(contentDisp); err == nil {
			filename = params["filename"]
			if filename == "" {
				if star := params["filename*"]; star != "" {
					if i := strings.Index(star, "''"); i >= 0 {
						star = star[i+2:]
					}
					filename, _ = url.PathUnescape(star)
				}
			}
		}
		filename = cleanSuggestedFilename(filename)
	}
	if mimeName == "" && len(sample) > 0 {
		mimeName = strings.ToLower(strings.TrimSpace(strings.SplitN(http.DetectContentType(sample), ";", 2)[0]))
	}
	limit := len(sample)
	if limit > 512 {
		limit = 512
	}
	hasNUL := bytes.IndexByte(sample[:limit], 0) >= 0
	isBinary = binaryMIME(mimeName) || hasNUL
	if isBinary && mimeName == "" {
		mimeName = "application/octet-stream"
	}
	return isBinary, mimeName, filename
}

func binaryBodyPreview(isBinary bool, mimeName, filename string, size int64) string {
	if !isBinary {
		return ""
	}
	if filename != "" {
		return fmt.Sprintf("二进制响应 · %s · %d 字节 · 建议文件名：%s", mimeName, size, filename)
	}
	return fmt.Sprintf("二进制响应 · %s · %d 字节", mimeName, size)
}
