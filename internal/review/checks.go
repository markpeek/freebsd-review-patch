package review

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/markpeek/freebsd-review-patch/internal/prepare"
	reviewskill "github.com/markpeek/freebsd-review-patch/skills/freebsd-review-patch"
)

// checkFile is a detailed check file and the triggers in its header comment:
//
//	<!--
//	paths: <glob> ...
//	patch: <regular expression>
//	-->
//
// A glob without a slash matches a file name in any directory; "**" matches
// any number of directories. The expression is matched against the patch.
type checkFile struct {
	name  string
	data  []byte
	paths []*regexp.Regexp
	patch *regexp.Regexp
}

const checksDir = "references/checks"

func loadChecks(files fs.FS) ([]checkFile, error) {
	names, err := fs.Glob(files, checksDir+"/*.md")
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, errors.New("no review check files are embedded")
	}
	sort.Strings(names)
	var checks []checkFile
	for _, name := range names {
		data, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, err
		}
		check, err := parseCheck(path.Base(name), data)
		if err != nil {
			return nil, err
		}
		checks = append(checks, check)
	}
	return checks, nil
}

func parseCheck(name string, data []byte) (checkFile, error) {
	check := checkFile{name: name, data: data}
	text := string(data)
	if !strings.HasPrefix(text, "<!--\n") {
		return check, fmt.Errorf("check file %s has no trigger header", name)
	}
	header, _, ok := strings.Cut(strings.TrimPrefix(text, "<!--\n"), "-->")
	if !ok {
		return check, fmt.Errorf("check file %s has an unterminated trigger header", name)
	}
	for _, line := range strings.Split(strings.TrimSpace(header), "\n") {
		key, value, ok := strings.Cut(line, ":")
		value = strings.TrimSpace(value)
		switch {
		case !ok:
			return check, fmt.Errorf("check file %s has a malformed trigger line %q", name, line)
		case key == "paths":
			for _, glob := range strings.Fields(value) {
				check.paths = append(check.paths, globPattern(glob))
			}
		case key == "patch" && value != "":
			re, err := regexp.Compile(value)
			if err != nil {
				return check, fmt.Errorf("check file %s: %w", name, err)
			}
			check.patch = re
		case key != "patch":
			return check, fmt.Errorf("check file %s has an unknown trigger %q", name, key)
		}
	}
	if len(check.paths) == 0 && check.patch == nil {
		return check, fmt.Errorf("check file %s has no triggers", name)
	}
	return check, nil
}

// globPattern converts a trigger glob to an anchored expression.
func globPattern(glob string) *regexp.Regexp {
	var expr strings.Builder
	if !strings.Contains(glob, "/") {
		expr.WriteString("(?:.*/)?")
	}
	for i := 0; i < len(glob); i++ {
		switch {
		case strings.HasPrefix(glob[i:], "**/"):
			expr.WriteString("(?:.*/)?")
			i += 2
		case strings.HasPrefix(glob[i:], "**"):
			expr.WriteString(".*")
			i++
		case glob[i] == '*':
			expr.WriteString("[^/]*")
		case glob[i] == '?':
			expr.WriteString("[^/]")
		default:
			expr.WriteString(regexp.QuoteMeta(glob[i : i+1]))
		}
	}
	return regexp.MustCompile("^" + expr.String() + "$")
}

func (c checkFile) matches(paths []string, patch []byte) bool {
	for _, file := range paths {
		for _, re := range c.paths {
			if re.MatchString(file) {
				return true
			}
		}
	}
	return c.patch != nil && c.patch.Match(patch)
}

// changedPaths reads the old and new repository paths of the prepared patch.
func changedPaths(m *prepare.Manifest, maxBytes int64) ([]string, error) {
	data, err := readFile(m.Files, maxBytes)
	if err != nil {
		return nil, err
	}
	var files []struct {
		Path    string `json:"path"`
		OldPath string `json:"old_path"`
	}
	if err := json.Unmarshal(data, &files); err != nil {
		return nil, fmt.Errorf("read changed-file list: %w", err)
	}
	var paths []string
	for _, file := range files {
		for _, p := range []string{file.Path, file.OldPath} {
			if p != "" {
				paths = append(paths, p)
			}
		}
	}
	return paths, nil
}

// selectChecks copies the check files whose triggers match the patch into
// dir/checks and returns their paths. Paths outside the source checkout let
// both reviewers read them with their inspection tools.
func selectChecks(m *prepare.Manifest, dir string, maxBytes int64) ([]string, error) {
	checks, err := loadChecks(reviewskill.Checks)
	if err != nil {
		return nil, err
	}
	paths, err := changedPaths(m, maxBytes)
	if err != nil {
		return nil, err
	}
	patch, err := readFile(m.Patch, maxBytes)
	if err != nil {
		return nil, err
	}
	var selected []string
	for _, check := range checks {
		if !check.matches(paths, patch) {
			continue
		}
		out := filepath.Join(dir, "checks")
		if err := os.MkdirAll(out, 0700); err != nil {
			return nil, err
		}
		target := filepath.Join(out, check.name)
		if err := os.WriteFile(target, check.data, 0600); err != nil {
			return nil, err
		}
		selected = append(selected, target)
	}
	return selected, nil
}
