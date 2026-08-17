// Package inventory scans collection directories and probes image metadata.
package inventory

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// FileItem describes a single discovered file.
type FileItem struct {
	Path     string
	Name     string
	Ext      string
	Size     int64
	Width    int
	Height   int
	Format   string
	ModTime  time.Time
	Checksum string
	ProbeErr string
}

// Inventory is the result of scanning a collection directory tree.
type Inventory struct {
	Root  string
	Items []FileItem
}

// Scan walks root recursively and probes every regular file.
// A failure probing one file is recorded on the item and never aborts the scan.
func Scan(root string) (*Inventory, error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("scan root: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("scan root %q is not a directory", root)
	}
	inv := &Inventory{Root: root}
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		inv.Items = append(inv.Items, *probe(path))
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(inv.Items, func(i, j int) bool { return inv.Items[i].Path < inv.Items[j].Path })
	return inv, nil
}

func probe(path string) *FileItem {
	item := &FileItem{Path: path, Name: filepath.Base(path), Ext: extOf(filepath.Base(path))}
	fi, err := os.Stat(path)
	if err != nil {
		item.ProbeErr = "stat: " + err.Error()
		return item
	}
	item.Size = fi.Size()
	item.ModTime = fi.ModTime()
	if w, h, format, derr := dimensions(path); derr != nil {
		item.ProbeErr = "dimensions: " + derr.Error()
	} else {
		item.Width, item.Height, item.Format = w, h, format
	}
	if sum, serr := checksum(path); serr != nil {
		if item.ProbeErr == "" {
			item.ProbeErr = "checksum: " + serr.Error()
		}
	} else {
		item.Checksum = sum
	}
	return item
}

func extOf(name string) string {
	e := filepath.Ext(name)
	if e == "" {
		return ""
	}
	return strings.ToLower(strings.TrimPrefix(e, "."))
}

// dimensions reads image width and height by sniffing the file header.
func dimensions(path string) (w, h int, format string, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, "", err
	}
	defer f.Close()
	head := make([]byte, 8)
	n, rerr := io.ReadFull(f, head)
	if rerr != nil && !errors.Is(rerr, io.ErrUnexpectedEOF) && !errors.Is(rerr, io.EOF) {
		return 0, 0, "", fmt.Errorf("read header: %w", rerr)
	}
	if n < 4 {
		return 0, 0, "", fmt.Errorf("file too small to identify image format")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return 0, 0, "", err
	}
	switch {
	case bytes.HasPrefix(head[:n], []byte{0xFF, 0xD8, 0xFF}):
		cfg, derr := jpeg.DecodeConfig(f)
		if derr != nil {
			return 0, 0, "", fmt.Errorf("decode jpeg: %w", derr)
		}
		return cfg.Width, cfg.Height, "jpeg", nil
	case bytes.HasPrefix(head[:n], []byte{0x89, 0x50, 0x4E, 0x47}):
		cfg, derr := png.DecodeConfig(f)
		if derr != nil {
			return 0, 0, "", fmt.Errorf("decode png: %w", derr)
		}
		return cfg.Width, cfg.Height, "png", nil
	case bytes.HasPrefix(head[:n], []byte("GIF8")):
		cfg, derr := gif.DecodeConfig(f)
		if derr != nil {
			return 0, 0, "", fmt.Errorf("decode gif: %w", derr)
		}
		return cfg.Width, cfg.Height, "gif", nil
	case (head[0] == 'I' && head[1] == 'I') || (head[0] == 'M' && head[1] == 'M'):
		tw, th, derr := tiffDimensions(f)
		if derr != nil {
			return 0, 0, "", derr
		}
		return tw, th, "tiff", nil
	default:
		return 0, 0, "", fmt.Errorf("unsupported or unrecognized image format")
	}
}

// tiffDimensions parses TIFF IFD tags 256/257 for width and height.
func tiffDimensions(r io.ReadSeeker) (int, int, error) {
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return 0, 0, err
	}
	hdr := make([]byte, 8)
	if _, err := io.ReadFull(r, hdr); err != nil {
		return 0, 0, fmt.Errorf("read tiff header: %w", err)
	}
	var bo binary.ByteOrder
	switch string(hdr[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 0, 0, fmt.Errorf("invalid tiff byte order")
	}
	if bo.Uint16(hdr[2:4]) != 42 {
		return 0, 0, fmt.Errorf("invalid tiff magic")
	}
	ifdOffset := bo.Uint32(hdr[4:8])
	if _, err := r.Seek(int64(ifdOffset), io.SeekStart); err != nil {
		return 0, 0, err
	}
	cntBuf := make([]byte, 2)
	if _, err := io.ReadFull(r, cntBuf); err != nil {
		return 0, 0, fmt.Errorf("read ifd count: %w", err)
	}
	count := bo.Uint16(cntBuf)
	entries := make([]byte, 12*int(count))
	if _, err := io.ReadFull(r, entries); err != nil {
		return 0, 0, fmt.Errorf("read ifd entries: %w", err)
	}
	width, height := 0, 0
	for i := 0; i < int(count); i++ {
		e := entries[i*12 : i*12+12]
		tag := bo.Uint16(e[0:2])
		typ := bo.Uint16(e[2:4])
		switch tag {
		case 256:
			width = readTIFFInt(bo, typ, e[8:12])
		case 257:
			height = readTIFFInt(bo, typ, e[8:12])
		}
	}
	if width == 0 || height == 0 {
		return 0, 0, fmt.Errorf("tiff dimensions not found in IFD")
	}
	return width, height, nil
}

func readTIFFInt(bo binary.ByteOrder, typ uint16, val []byte) int {
	switch typ {
	case 3: // SHORT
		return int(bo.Uint16(val[0:2]))
	case 4: // LONG
		return int(bo.Uint32(val[0:4]))
	default:
		return int(bo.Uint32(val[0:4]))
	}
}

func checksum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
