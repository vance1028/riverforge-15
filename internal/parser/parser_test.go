package parser

import "testing"

func TestParseValid(t *testing.T) {
	cases := []struct {
		in                  string
		ed, auth, work, ext string
	}{
		{"5届_张三_001.jpg", "5", "张三", "1", "jpg"},
		{"5_张三_001.png", "5", "张三", "1", "png"},
		{"2021-LiSi-002.tif", "2021", "LiSi", "2", "tif"},
		{"10届_让·皮埃尔_007.jpeg", "10", "让·皮埃尔", "7", "jpeg"},
		{"2届_王五_000.bmp", "2", "王五", "0", "bmp"},
	}
	for _, c := range cases {
		p, err := Parse(c.in)
		if err != nil {
			t.Fatalf("Parse(%q) unexpected error: %v", c.in, err)
		}
		if p.Edition != c.ed {
			t.Errorf("Parse(%q) edition: got %q want %q", c.in, p.Edition, c.ed)
		}
		if p.Author != c.auth {
			t.Errorf("Parse(%q) author: got %q want %q", c.in, p.Author, c.auth)
		}
		if p.WorkNumber != c.work {
			t.Errorf("Parse(%q) work: got %q want %q", c.in, p.WorkNumber, c.work)
		}
		if p.Ext != c.ext {
			t.Errorf("Parse(%q) ext: got %q want %q", c.in, p.Ext, c.ext)
		}
	}
}

func TestParseInvalid(t *testing.T) {
	bad := []string{
		"random_file.jpg",
		"5_001.jpg",
		"5_张三.jpg",
		"张三_5_001.jpg",
		"5_张三_001",
		"",
	}
	for _, b := range bad {
		if _, err := Parse(b); err == nil {
			t.Errorf("Parse(%q) expected error, got nil", b)
		}
	}
}

func TestParseErrorType(t *testing.T) {
	_, err := Parse("nope.jpg")
	if !IsParseError(err) {
		t.Fatalf("expected ParseError, got %T: %v", err, err)
	}
}

func TestKey(t *testing.T) {
	p, _ := Parse("5届_张三_001.jpg")
	if Key(p) != "5\x00张三\x001" {
		t.Fatalf("unexpected key %q", Key(p))
	}
	if Key(nil) != "" {
		t.Fatalf("nil key should be empty")
	}
}
