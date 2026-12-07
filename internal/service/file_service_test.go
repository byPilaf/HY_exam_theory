package service

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

func buildValidPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("生成测试 PNG 失败: %v", err)
	}
	return buf.Bytes()
}

func TestValidateUploadedImageContent(t *testing.T) {
	pngBytes := buildValidPNG(t)
	if err := validateUploadedImageContent(".png", pngBytes); err != nil {
		t.Fatalf("合法 PNG 应通过校验: %v", err)
	}

	// 伪造 .png 扩展名的 HTML/脚本必须拦截。
	if err := validateUploadedImageContent(".png", []byte("<html><script>alert(1)</script></html>")); err == nil {
		t.Fatalf("伪造 .png 扩展名的 HTML 必须被拦截")
	}
	// PNG 内容声明为 .jpg 必须拦截。
	if err := validateUploadedImageContent(".jpg", pngBytes); err == nil {
		t.Fatalf("PNG 字节流伪装为 .jpg 必须被拦截")
	}
	// 非白名单扩展名（.html/.svg/.txt）不得通过白名单。
	for _, badExt := range []string{".html", ".htm", ".svg", ".js", ".txt"} {
		if _, ok := allowedImageExts[badExt]; ok {
			t.Fatalf("危险扩展名 %s 不应出现在白名单中", badExt)
		}
	}
}

func TestFileServiceUploadRejectsNonImage(t *testing.T) {
	svc := NewFileService(nil, nil)
	if _, err := svc.Upload(nil, "question", "xss.html", []byte("<script>alert(1)</script>")); err == nil {
		t.Fatalf("上传 .html 必须被拦截")
	}
	if _, err := svc.Upload(nil, "question", "note.txt", []byte("plain text")); err == nil {
		t.Fatalf("上传 .txt 必须被拦截")
	}
	if _, err := svc.Upload(nil, "question", "fake.png", []byte("not a png")); err == nil {
		t.Fatalf("伪造图片内容必须被拦截")
	}
}

func TestTruncateFileName(t *testing.T) {
	longName := strings.Repeat("测", 300) + ".png"
	got := truncateFileName(longName, 255)
	if len([]rune(got)) != 255 || !strings.HasSuffix(got, ".png") {
		t.Fatalf("截断后应保留 .png 且总长 255 字符，实际 len=%d suffix=%q", len([]rune(got)), got[len(got)-4:])
	}
}
