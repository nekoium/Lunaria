//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiagnosticLogRotatesAndStaysBounded(t *testing.T) {
	dir := t.TempDir()
	l := &diagLog{max: 200}
	l.printf("ignored before setDir")
	l.setDir(dir)
	path := filepath.Join(dir, logName)
	if _, err := os.Stat(path); err == nil {
		t.Fatal("log written before a folder was set")
	}
	for i := 0; i < 50; i++ {
		l.printf("entry %02d %s", i, strings.Repeat("x", 20))
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "entry 49") {
		t.Fatalf("latest entry missing: %v %q", err, data)
	}
	rolled, err := os.ReadFile(path + ".1")
	if err != nil || len(rolled) == 0 {
		t.Fatalf("no rolled log: %v", err)
	}
	for _, name := range []string{path, path + ".1"} {
		if info, _ := os.Stat(name); info.Size() > 200+60 {
			t.Fatalf("%s grew to %d bytes", name, info.Size())
		}
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Fatalf("log folder has %d files; want 2", len(entries))
	}
}

func TestDiagnosticLogDisabledWithoutFolder(t *testing.T) {
	l := &diagLog{max: 100}
	l.setDir("")
	l.printf("nothing")
	if l.path != "" {
		t.Fatal("logger enabled without a folder")
	}
}
