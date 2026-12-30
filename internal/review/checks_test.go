package review

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/markpeek/freebsd-review-patch/internal/prepare"
	reviewskill "github.com/markpeek/freebsd-review-patch/skills/freebsd-review-patch"
)

// TestEmbeddedChecksMatchGuidance keeps the guidance links and the embedded
// check files in step, and requires a valid trigger header in each file.
func TestEmbeddedChecksMatchGuidance(t *testing.T) {
	checks, err := loadChecks(reviewskill.Checks)
	if err != nil {
		t.Fatal(err)
	}
	embedded := map[string]bool{}
	for _, check := range checks {
		embedded[check.name] = true
		if !strings.Contains(reviewskill.Guidance, "(checks/"+check.name+")") {
			t.Errorf("guidance does not link %s", check.name)
		}
	}
	for _, link := range regexp.MustCompile(`\(checks/([^)]+)\)`).FindAllStringSubmatch(reviewskill.Guidance, -1) {
		if !embedded[link[1]] {
			t.Errorf("guidance links missing check file %s", link[1])
		}
	}
}

func TestCheckHeaders(t *testing.T) {
	for name, data := range map[string]string{
		"no header":    "# Checks\n",
		"unterminated": "<!--\npaths: *.c\n",
		"no triggers":  "<!--\npaths:\npatch:\n-->\n",
		"bad regexp":   "<!--\npatch: (\n-->\n",
		"unknown key":  "<!--\nfiles: *.c\n-->\n",
		"no colon":     "<!--\n*.c\n-->\n",
	} {
		files := fstest.MapFS{checksDir + "/bad.md": {Data: []byte(data)}}
		if _, err := loadChecks(files); err == nil {
			t.Errorf("%s: accepted invalid check file", name)
		}
	}
	if _, err := loadChecks(fstest.MapFS{}); err == nil {
		t.Error("accepted an empty check set")
	}
}

func TestGlobPattern(t *testing.T) {
	for _, tc := range []struct {
		glob, path string
		match      bool
	}{
		{"*.c", "sys/kern/kern_jail.c", true},
		{"*.c", "kern_jail.c", true},
		{"*.c", "sys/kern/kern_jail.cc", false},
		{"Makefile*", "bin/sh/Makefile.inc", true},
		{"sys/**", "sys/kern/kern_jail.c", true},
		{"sys/**", "usr.sbin/sys/x.c", false},
		{"**/tests/**", "bin/sh/tests/builtins/a.sh", true},
		{"**/tests/**", "tests/sys/kern/a.c", true},
		{"tests/**", "bin/sh/tests/a.sh", false},
		{"sys/conf/**", "sys/conf/files.amd64", true},
		{"sys/kern/kern_?rot.c", "sys/kern/kern_prot.c", true},
		{"ObsoleteFiles.inc", "ObsoleteFiles.inc", true},
		{"a.b", "axb", false},
	} {
		if got := globPattern(tc.glob).MatchString(tc.path); got != tc.match {
			t.Errorf("glob %q on %q: want %t", tc.glob, tc.path, tc.match)
		}
	}
}

func TestCheckSelection(t *testing.T) {
	for _, tc := range []struct {
		name, patch string
		paths       []string
		want        []string
	}{
		{"manual page only", "+.Sh NAME\n", []string{"share/man/man4/foo.4"}, nil},
		{"new manual page", "new file mode 100644\n+.Sh NAME\n", []string{"share/man/man4/foo.4"}, []string{"build-and-tests.md"}},
		{"Makefile", "+SRCS+= a.c\n", []string{"bin/sh/Makefile"}, []string{"build-and-tests.md"}},
		{"userland C", "+\tn = snprintf(buf, sizeof(buf), \"%d\", x);\n", []string{"bin/ls/ls.c"}, []string{"c-and-libc.md"}},
		{"userland atomics", "+\tatomic_store_int(&x, 1);\n", []string{"lib/libc/gen/a.c"}, []string{"c-and-libc.md", "locking-and-concurrency.md"}},
		{"jail privilege", "+\tcase PRIV_NETGRAPH:\n", []string{"sys/kern/kern_jail.c"}, []string{"c-and-libc.md", "credentials-and-jails.md", "locking-and-concurrency.md"}},
		{"system call table", "+\t\tint fd\n", []string{"sys/kern/syscalls.master"}, []string{"locking-and-concurrency.md", "syscalls.md"}},
		{"context lines do not select", " \tKASSERT(cred != NULL, (\"ucred\"));\n \tcrhold(cred);\n-\tx = 1;\n+\tx = 2;\n", []string{"sys/kern/vfs_foo.c"}, []string{"c-and-libc.md", "locking-and-concurrency.md"}},
		{"added assertion", "+\tKASSERT(x != 0, (\"x\"));\n", []string{"sys/kern/vfs_foo.c"}, []string{"build-and-tests.md", "c-and-libc.md", "locking-and-concurrency.md"}},
		{"changed credential use", "-\tcrfree(cred);\n+\tcrfree(td->td_ucred);\n", []string{"sys/kern/vfs_foo.c"}, []string{"c-and-libc.md", "credentials-and-jails.md", "locking-and-concurrency.md"}},
		{"SVN new file", "Index: share/misc/foo\n--- share/misc/foo\t(nonexistent)\n+++ share/misc/foo\t(revision 1)\n@@ -0,0 +1 @@\n+x\n", []string{"share/misc/foo"}, []string{"build-and-tests.md"}},
		{"structure member", "@@ -10,6 +10,7 @@ struct foo {\n \tint a;\n+\tint b;\n", []string{"include/foo.h"}, []string{"build-and-tests.md", "c-and-libc.md"}},
		{"Linux system call table", "+\t\tint fd\n", []string{"sys/compat/linux/syscalls.master"}, []string{"locking-and-concurrency.md", "syscalls.md"}},
		{"devfs rules", "+\tx = 1;\n", []string{"sys/fs/devfs/devfs_rule.c"}, []string{"c-and-libc.md", "credentials-and-jails.md", "io-and-parsing.md", "locking-and-concurrency.md"}},
		{"renamed driver", "+\tm = m_pullup(m, sizeof(*ip));\n", []string{"sys/dev/foo/foo.c", "sys/dev/bar/bar.c"}, []string{"c-and-libc.md", "io-and-parsing.md", "locking-and-concurrency.md"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := checkManifest(t, tc.paths, tc.patch)
			dir := t.TempDir()
			selected, err := selectChecks(m, dir, 1<<20)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, file := range selected {
				if filepath.Dir(file) != filepath.Join(dir, "checks") {
					t.Fatalf("check copied outside the analysis directory: %s", file)
				}
				data, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				want, err := reviewskill.Checks.ReadFile(checksDir + "/" + filepath.Base(file))
				if err != nil || string(data) != string(want) {
					t.Fatalf("copied check differs from the embedded file: %s, %v", file, err)
				}
				got = append(got, filepath.Base(file))
			}
			sort.Strings(got)
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Fatalf("selected %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCheckSelectionMissingFiles(t *testing.T) {
	m := checkManifest(t, []string{"a.c"}, "")
	m.Files = filepath.Join(t.TempDir(), "missing.json")
	if _, err := selectChecks(m, t.TempDir(), 1<<20); err == nil {
		t.Fatal("selected checks without a changed-file list")
	}
}

// checkManifest writes a changed-file list whose paths are renamed pairs when
// two are given, and a patch with the given body.
func checkManifest(t *testing.T, paths []string, body string) *prepare.Manifest {
	t.Helper()
	dir := t.TempDir()
	m := &prepare.Manifest{Files: filepath.Join(dir, "files.json"), Patch: filepath.Join(dir, "review.patch")}
	entry := `{"path":"` + paths[0] + `"}`
	if len(paths) == 2 {
		entry = `{"path":"` + paths[1] + `","old_path":"` + paths[0] + `"}`
	}
	writeTestFile(t, m.Files, "["+entry+"]")
	writeTestFile(t, m.Patch, "diff --git a/"+paths[0]+" b/"+paths[len(paths)-1]+"\n"+body)
	return m
}

func TestPromptNamesSelectedChecks(t *testing.T) {
	m := preparedFixture(t)
	selected := []string{filepath.Join(m.Directory, "analysis-x", "checks", "syscalls.md")}
	text, err := prompt(m, selected, 1<<20, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "- "+selected[0]+"\n") || strings.Contains(text, "No detailed check file matched") {
		t.Fatalf("prompt does not name the selected check file:\n%s", text)
	}
}
