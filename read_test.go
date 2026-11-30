package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func on() *bool  { v := true; return &v }
func off() *bool { v := false; return &v }

// setLineNumbers runs a test as if the server was started with -line-numbers.
func setLineNumbers(t *testing.T) {
	t.Helper()
	lineNumbersDefault = true
	t.Cleanup(func() { lineNumbersDefault = false })
}

// With -line-numbers, every read tool numbers unless the call says otherwise.
func TestLineNumbersFlagSetsDefault(t *testing.T) {
	newRepo(t)
	ctx := context.Background()
	if _, _, err := WriteFile(ctx, nil, WriteFileInput{Path: "a.md", Content: "one\n", Message: "add a", AuthorEmail: "test@example.com"}); err != nil {
		t.Fatal(err)
	}
	setLineNumbers(t)
	for _, arg := range []*bool{nil, off()} {
		want := "     1\tone\n"
		if arg != nil {
			want = "one\n"
		}
		file, _, err := ReadFile(ctx, nil, ReadFileInput{Paths: []string{"a.md"}, ShowLineNumbers: arg})
		if err != nil {
			t.Fatal(err)
		}
		if got := resultText(file); got != "a.md\n"+want+"\n" {
			t.Errorf("read_file = %q", got)
		}
		lines, _, err := ReadLines(ctx, nil, ReadLinesInput{Path: "a.md", ShowLineNumbers: arg})
		if err != nil {
			t.Fatal(err)
		}
		if got := resultText(lines); got != want {
			t.Errorf("read_lines = %q, want %q", got, want)
		}
		at, _, err := FileAt(ctx, nil, FileAtInput{Path: "a.md", Ref: "HEAD", ShowLineNumbers: arg})
		if err != nil {
			t.Fatal(err)
		}
		if got := resultText(at); got != want {
			t.Errorf("file_at = %q, want %q", got, want)
		}
	}
}

// The description has to name the default in effect: it is all an agent has to
// go on.
func TestLineNumbersDocFollowsFlag(t *testing.T) {
	if doc := lineNumbersDoc(); !strings.Contains(doc, "show_line_numbers=true") {
		t.Errorf("off: %q", doc)
	}
	setLineNumbers(t)
	if doc := lineNumbersDoc(); !strings.Contains(doc, "show_line_numbers=false") {
		t.Errorf("on: %q", doc)
	}
}

// The text result is numbered, cat -n style; the typed content stays the raw
// file, so it can be written back as is.
func TestReadFileNumbersTextNotContent(t *testing.T) {
	ctx := searchVault(t, map[string]string{"a.md": "alpha\nbeta\n"})
	res, out, err := ReadFile(ctx, nil, ReadFileInput{Paths: []string{"a.md"}, ShowLineNumbers: on()})
	if err != nil {
		t.Fatal(err)
	}
	if want := "a.md\n     1\talpha\n     2\tbeta\n\n"; resultText(res) != want {
		t.Errorf("text = %q, want %q", resultText(res), want)
	}
	if out.Entries[0].Content != "alpha\nbeta\n" {
		t.Errorf("content = %q", out.Entries[0].Content)
	}
}

func TestReadFileUnnumberedByDefault(t *testing.T) {
	ctx := searchVault(t, map[string]string{"a.md": "alpha\nbeta"})
	res, _, err := ReadFile(ctx, nil, ReadFileInput{Paths: []string{"a.md"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := "a.md\nalpha\nbeta\n\n"; resultText(res) != want {
		t.Errorf("text = %q, want %q", resultText(res), want)
	}
}

// read_lines numbers from where the range starts, and its content is the raw
// lines, like read_file's.
func TestReadLinesNumbersFromStart(t *testing.T) {
	ctx := searchVault(t, map[string]string{"a.md": "one\ntwo\nthree\nfour\n"})
	res, out, err := ReadLines(ctx, nil, ReadLinesInput{Path: "a.md", Start: 2, End: 3, ShowLineNumbers: on()})
	if err != nil {
		t.Fatal(err)
	}
	if want := "     2\ttwo\n     3\tthree\n"; resultText(res) != want {
		t.Errorf("text = %q, want %q", resultText(res), want)
	}
	if out.Content != "two\nthree\n" {
		t.Errorf("content = %q", out.Content)
	}
	res, _, err = ReadLines(ctx, nil, ReadLinesInput{Path: "a.md", Start: 2, End: 3})
	if err != nil {
		t.Fatal(err)
	}
	if resultText(res) != "two\nthree\n" {
		t.Errorf("unnumbered text = %q", resultText(res))
	}
}

// An empty range says so in the text, but the content is empty: the message
// is not part of the file.
func TestReadLinesEmptyRange(t *testing.T) {
	ctx := searchVault(t, map[string]string{"a.md": "one\n"})
	res, out, err := ReadLines(ctx, nil, ReadLinesInput{Path: "a.md", Start: 5})
	if err != nil {
		t.Fatal(err)
	}
	if out.Content != "" || !strings.Contains(resultText(res), "file has 1 lines") {
		t.Errorf("content = %q, text = %q", out.Content, resultText(res))
	}
}

func readFiles(t *testing.T, ctx context.Context, in ReadFileInput) ReadFileOutput {
	t.Helper()
	_, out, err := ReadFile(ctx, nil, in)
	if err != nil {
		t.Fatalf("read_file: %v", err)
	}
	return out
}

// One entry per path, in order, duplicates preserved.
func TestReadFileBatchOrder(t *testing.T) {
	ctx := searchVault(t, map[string]string{
		"a.md": "alpha\n", "b.md": "beta\n", "sub/c.md": "gamma\n",
	})
	paths := []string{"sub/c.md", "a.md", "sub/c.md", "b.md"}
	out := readFiles(t, ctx, ReadFileInput{Paths: paths})
	if len(out.Entries) != len(paths) {
		t.Fatalf("want %d entries, got %d", len(paths), len(out.Entries))
	}
	want := []string{"gamma\n", "alpha\n", "gamma\n", "beta\n"}
	for i := range paths {
		if out.Entries[i].Path != paths[i] || out.Entries[i].Content != want[i] {
			t.Fatalf("entry %d: %+v", i, out.Entries[i])
		}
	}
}

// A bad path is reported in its entry, not by failing the whole batch — a
// binary file included, which used to be a hard error.
func TestReadFilePerEntryErrors(t *testing.T) {
	ctx := searchVault(t, map[string]string{"a.md": "alpha\n"})
	if err := os.WriteFile(filepath.Join(root, "bin.dat"), []byte{0x00, 0x01, 0x02}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	out := readFiles(t, ctx, ReadFileInput{Paths: []string{"a.md", "missing.md", "dir", "bin.dat"}})
	if out.Entries[0].Content != "alpha\n" {
		t.Errorf("good file: %+v", out.Entries[0])
	}
	for i, want := range map[int]string{1: "no such file", 2: "directory", 3: "binary"} {
		if !strings.Contains(out.Entries[i].Error, want) {
			t.Errorf("entry %d: want error containing %q, got %+v", i, want, out.Entries[i])
		}
	}
}

// cap bounds each file and never splits a rune.
func TestReadFileCap(t *testing.T) {
	ctx := searchVault(t, map[string]string{"u.md": "瀬戸内国際芸術祭\n"})
	for cap := 1; cap < 12; cap++ {
		e := readFiles(t, ctx, ReadFileInput{Paths: []string{"u.md"}, Cap: cap}).Entries[0]
		if len(e.Content) > cap {
			t.Fatalf("cap %d exceeded: %d bytes", cap, len(e.Content))
		}
		if !e.Truncated {
			t.Fatalf("cap %d: want truncated", cap)
		}
		if strings.ContainsRune(e.Content, '�') {
			t.Fatalf("cap %d split a rune: %q", cap, e.Content)
		}
	}
	// A file that exactly fills the cap is complete, not truncated.
	ctx = searchVault(t, map[string]string{"x.md": "abcde"})
	if e := readFiles(t, ctx, ReadFileInput{Paths: []string{"x.md"}, Cap: 5}).Entries[0]; e.Truncated || e.Content != "abcde" {
		t.Fatalf("exact fit: %+v", e)
	}
}

// The whole call is bounded by maxFileBytes, so batching cannot return more
// than a single read ever could; later paths say why they have no content.
func TestReadFileTotalBudget(t *testing.T) {
	big := strings.Repeat("x", 700*1024)
	ctx := searchVault(t, map[string]string{"one.md": big, "two.md": big, "three.md": "small\n"})
	out := readFiles(t, ctx, ReadFileInput{Paths: []string{"one.md", "two.md", "three.md"}})
	total := 0
	for _, e := range out.Entries {
		total += e.Bytes
	}
	if total > maxFileBytes {
		t.Fatalf("returned %d bytes, over the %d budget", total, maxFileBytes)
	}
	if !out.Truncated {
		t.Error("want the call flagged as truncated")
	}
	if out.Entries[2].Error == "" {
		t.Errorf("third file should say why it was not read: %+v", out.Entries[2])
	}
}

func TestReadFileRejectsEscapesAndEmptyList(t *testing.T) {
	ctx := searchVault(t, map[string]string{"a.md": "alpha\n"})
	if _, _, err := ReadFile(ctx, nil, ReadFileInput{}); err == nil {
		t.Error("empty paths: want an error")
	}
	for _, p := range []string{"../outside.md", "/etc/passwd", ".git/config"} {
		if _, _, err := ReadFile(ctx, nil, ReadFileInput{Paths: []string{"a.md", p}}); err == nil {
			t.Errorf("%s: want an error", p)
		}
	}
}
