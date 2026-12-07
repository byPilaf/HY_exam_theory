package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalFileStoreSave(t *testing.T) {
	tmpDir := t.TempDir()
	store := NewLocalFileStore(tmpDir, "/uploads")
	content := []byte("hello exam-theory image bytes")

	stored, err := store.Save(context.Background(), "question", "demo.PNG", bytes.NewReader(content))
	if err != nil {
		t.Fatalf("保存文件失败: %v", err)
	}
	if stored.FileType != "png" {
		t.Errorf("期望扩展名为 png，实际 %q", stored.FileType)
	}
	if stored.FileSize != int64(len(content)) {
		t.Errorf("期望大小为 %d，实际 %d", len(content), stored.FileSize)
	}
	expectedSum := sha256.Sum256(content)
	if stored.FileHash != hex.EncodeToString(expectedSum[:]) {
		t.Errorf("哈希不匹配: got %s", stored.FileHash)
	}
	if !strings.HasPrefix(stored.FilePath, "/uploads/question/") || !strings.HasSuffix(stored.FilePath, ".png") {
		t.Errorf("对外访问路径格式异常: %q", stored.FilePath)
	}

	relDisk := strings.TrimPrefix(stored.FilePath, "/uploads/")
	diskFile := filepath.Join(tmpDir, filepath.FromSlash(relDisk))
	gotBytes, err := os.ReadFile(diskFile)
	if err != nil {
		t.Fatalf("读取落盘文件失败: %v", err)
	}
	if !bytes.Equal(gotBytes, content) {
		t.Errorf("落盘文件内容与原内容不一致")
	}

	// 测试删除文件
	if err := store.Delete(context.Background(), stored.FilePath); err != nil {
		t.Fatalf("删除落盘文件失败: %v", err)
	}
	if _, err := os.Stat(diskFile); !os.IsNotExist(err) {
		t.Fatalf("期望文件已删除，实际 stat err=%v", err)
	}
}

func TestLocalFileStoreTraversalAndSanitize(t *testing.T) {
	tmpDir := t.TempDir()
	store := NewLocalFileStore(tmpDir, "/uploads")

	// 恶意子目录（.. 或绝对路径）应被收口到 misc 目录，不得逃逸出 baseDir。
	for _, badDir := range []string{"../escape", "/etc", `C:\Windows\System32`} {
		stored, err := store.Save(context.Background(), badDir, "a.png", bytes.NewReader([]byte("x")))
		if err != nil {
			t.Fatalf("保存 %q 失败: %v", badDir, err)
		}
		if !strings.HasPrefix(stored.FilePath, "/uploads/misc/") {
			t.Errorf("危险子目录 %q 应回落至 /uploads/misc/，实际 %q", badDir, stored.FilePath)
		}
	}

	// Delete 遇到逃逸路径必须拦截。
	if err := store.Delete(context.Background(), "/uploads/../../escape.txt"); err == nil {
		t.Fatalf("Delete 遇到目录穿越路径应返回错误")
	}
}
