package review

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestFindingPatchSides(t *testing.T) {
	deleted := "diff --git a/file.go b/file.go\ndeleted file mode 100644\n--- a/file.go\n+++ /dev/null\n@@ -1 +0,0 @@\n-removed\n"
	added := "diff --git a/file.go b/file.go\nnew file mode 100644\n--- /dev/null\n+++ b/file.go\n@@ -0,0 +1 @@\n+added\n"
	quoted := "diff --git a/file.go b/file.go\n--- \"a/file.go\"\n+++ \"b/file.go\"\n@@ -1 +1 @@\n-before\n+after\n"
	rename := "diff --git a/old.go b/file.go\nsimilarity index 100%\nrename from old.go\nrename to file.go\n"
	for _, tc := range []struct {
		name, patch, side string
		line              int
		anchored          bool
	}{
		{"deleted old side", deleted, "old", 1, true},
		{"deleted new side", deleted, "new", 1, false},
		{"deleted nonexistent line", deleted, "new", 99999, false},
		{"added new side", added, "new", 1, true},
		{"added old side", added, "old", 1, false},
		{"added nonexistent line", added, "old", 99999, false},
		{"quoted valid line", quoted, "new", 1, true},
		{"quoted invalid line", quoted, "new", 99999, false},
		{"rename without hunks", rename, "new", 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := preparedFixture(t)
			writeTestFile(t, m.Patch, tc.patch)
			var report Report
			if err := json.Unmarshal([]byte(validReport), &report); err != nil {
				t.Fatal(err)
			}
			report.Findings[0].Side = tc.side
			report.Findings[0].StartLine, report.Findings[0].EndLine = tc.line, tc.line
			data, err := json.Marshal(report)
			if err != nil {
				t.Fatal(err)
			}
			parsed, err := parseReport(data, m, 1<<20)
			if err != nil {
				t.Fatalf("rejected a structurally valid finding: %v", err)
			}
			if (len(parsed.Findings) == 1) != tc.anchored || len(parsed.Findings)+len(parsed.Unanchored) != 1 {
				t.Fatalf("anchoring: want %t, got %d anchored and %d unanchored", tc.anchored, len(parsed.Findings), len(parsed.Unanchored))
			}
		})
	}
}

// TestFindingPathNormalization keeps a finding that cites the absolute path
// of a checkout file, and rejects paths that name no file.
func TestFindingPathNormalization(t *testing.T) {
	m := preparedFixture(t)
	absolute := strings.Replace(validReport, `"path":"file.go"`, `"path":"`+m.Baseline.Root+`/file.go"`, 1)
	report, err := parseReport([]byte(absolute), m, 1<<20)
	if err != nil || len(report.Findings) != 1 || report.Findings[0].Path != "file.go" {
		t.Fatalf("absolute checkout path not made relative: %+v, %v", report, err)
	}
	for _, bad := range []string{".", "..", "/etc/passwd", m.Baseline.Root + "/../x"} {
		data := strings.Replace(validReport, `"path":"file.go"`, `"path":"`+bad+`"`, 1)
		if _, err := parseReport([]byte(data), m, 1<<20); err == nil {
			t.Errorf("accepted finding path %q", bad)
		}
	}
}

func TestParseHunksCRLF(t *testing.T) {
	hunks := parseHunks("diff --git a/x.c b/x.c\r\n--- a/x.c\r\n+++ b/x.c\r\n@@ -1,2 +1,2 @@\r\n a\r\n-b\r\n+c\r\n", 1)
	if !inHunk(hunks["new"]["x.c"], 2, 2) || !inHunk(hunks["old"]["x.c"], 1, 2) {
		t.Fatalf("CRLF patch hunks not parsed: %+v", hunks)
	}
}
