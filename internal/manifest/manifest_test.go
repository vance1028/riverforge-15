package manifest

import (
	"sort"
	"strings"
	"testing"
)

func TestLoadFromCSV(t *testing.T) {
	csvData := "edition,author,work_number,member_id,title\n" +
		"5,张三,001,M2021-A,春山图\n" +
		"5,张三,002,M2021-A,秋水图\n" +
		"6,李四,001,M2022-B,远眺\n"
	m, err := LoadFrom(strings.NewReader(csvData))
	if err != nil {
		t.Fatal(err)
	}
	if m.Size() != 3 {
		t.Fatalf("size: got %d want 3", m.Size())
	}
	e, ok := m.Lookup("5", "张三", "1")
	if !ok {
		t.Fatal("expected lookup for 5/张三/1")
	}
	if e.Title != "春山图" {
		t.Errorf("title: got %q", e.Title)
	}
	if e.WorkNumber != "1" {
		t.Errorf("work number should be normalized: got %q", e.WorkNumber)
	}
	entries := m.Entries()
	titles := []string{entries[0].Title, entries[1].Title, entries[2].Title}
	sort.Strings(titles)
	want := []string{"春山图", "秋水图", "远眺"}
	for i := range want {
		if titles[i] != want[i] {
			t.Errorf("entry title %d: got %q want %q", i, titles[i], want[i])
		}
	}
}

func TestLoadMissingField(t *testing.T) {
	csvData := "edition,author,work_number\n5,,001\n"
	if _, err := LoadFrom(strings.NewReader(csvData)); err == nil {
		t.Fatal("expected error for missing author")
	}
}

func TestLoadDuplicate(t *testing.T) {
	csvData := "edition,author,work_number\n5,张三,001\n5,张三,001\n"
	if _, err := LoadFrom(strings.NewReader(csvData)); err == nil {
		t.Fatal("expected error for duplicate manifest entry")
	}
}

func TestLoadReorderedColumns(t *testing.T) {
	csvData := "work_number,edition,author,member_id,title\n001,5,张三,M1,T1\n"
	m, err := LoadFrom(strings.NewReader(csvData))
	if err != nil {
		t.Fatal(err)
	}
	e, ok := m.Lookup("5", "张三", "1")
	if !ok {
		t.Fatal("expected lookup to succeed with reordered columns")
	}
	if e.MemberID != "M1" || e.Title != "T1" {
		t.Errorf("fields misaligned: %+v", e)
	}
}
