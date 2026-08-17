package inventory

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func writePNGFile(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.Black)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func writeJPEGFile(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.Black)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := jpeg.Encode(f, img, nil); err != nil {
		t.Fatal(err)
	}
}

func makeTIFFBytes(bo binary.ByteOrder, w, h int) []byte {
	var buf bytes.Buffer
	if bo == binary.LittleEndian {
		buf.WriteString("II")
	} else {
		buf.WriteString("MM")
	}
	binary.Write(&buf, bo, uint16(42))
	binary.Write(&buf, bo, uint32(8))
	binary.Write(&buf, bo, uint16(4))
	writeEntry := func(tag, typ uint16, val uint16) {
		binary.Write(&buf, bo, tag)
		binary.Write(&buf, bo, typ)
		binary.Write(&buf, bo, uint32(1))
		var vb [4]byte
		bo.PutUint16(vb[:2], val)
		buf.Write(vb[:])
	}
	writeEntry(256, 3, uint16(w))
	writeEntry(257, 3, uint16(h))
	writeEntry(258, 3, 8)
	writeEntry(259, 3, 1)
	binary.Write(&buf, bo, uint32(0))
	buf.Write(make([]byte, w*h))
	return buf.Bytes()
}

func TestScanImages(t *testing.T) {
	dir := t.TempDir()
	writePNGFile(t, filepath.Join(dir, "5_张三_001.png"), 10, 8)
	writeJPEGFile(t, filepath.Join(dir, "5_张三_002.jpg"), 12, 9)
	if err := os.WriteFile(filepath.Join(dir, "6_李四_001.tif"), makeTIFFBytes(binary.LittleEndian, 4, 3), 0o644); err != nil {
		t.Fatal(err)
	}
	inv, err := Scan(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.Items) != 3 {
		t.Fatalf("items: got %d want 3", len(inv.Items))
	}
	byExt := map[string]*FileItem{}
	for i := range inv.Items {
		byExt[inv.Items[i].Ext] = &inv.Items[i]
	}
	if pngItem := byExt["png"]; pngItem == nil || pngItem.Width != 10 || pngItem.Height != 8 || pngItem.Format != "png" {
		t.Errorf("png item unexpected: %+v", pngItem)
	}
	if jpgItem := byExt["jpg"]; jpgItem == nil || jpgItem.Width != 12 || jpgItem.Height != 9 || jpgItem.Format != "jpeg" {
		t.Errorf("jpg item unexpected: %+v", jpgItem)
	}
	if tiffItem := byExt["tif"]; tiffItem == nil || tiffItem.Width != 4 || tiffItem.Height != 3 || tiffItem.Format != "tiff" {
		t.Errorf("tiff item unexpected: %+v", tiffItem)
	}
	if item := byExt["png"]; item.Checksum == "" {
		t.Error("expected non-empty checksum")
	}
}

func TestScanNonImageAndEmpty(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "empty.jpg"), []byte{}, 0o644); err != nil {
		t.Fatal(err)
	}
	inv, err := Scan(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.Items) != 2 {
		t.Fatalf("items: got %d want 2", len(inv.Items))
	}
	for _, it := range inv.Items {
		if it.ProbeErr == "" {
			t.Errorf("expected probe error for %s", it.Name)
		}
	}
}

func TestScanMissingDir(t *testing.T) {
	if _, err := Scan(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("expected error for missing directory")
	}
}

func TestScanNestedDirs(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "第5届", "张三")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	writePNGFile(t, filepath.Join(sub, "5_张三_001.png"), 4, 4)
	inv, err := Scan(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.Items) != 1 {
		t.Fatalf("items: got %d want 1", len(inv.Items))
	}
	if filepath.Dir(inv.Items[0].Path) != sub {
		t.Errorf("expected nested path, got %q", inv.Items[0].Path)
	}
}

func TestScanTIFFBigEndian(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "7_赵六_001.tif"), makeTIFFBytes(binary.BigEndian, 5, 4), 0o644); err != nil {
		t.Fatal(err)
	}
	inv, err := Scan(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.Items) != 1 || inv.Items[0].Width != 5 || inv.Items[0].Height != 4 || inv.Items[0].Format != "tiff" {
		t.Fatalf("unexpected tiff item: %+v", inv.Items)
	}
}
