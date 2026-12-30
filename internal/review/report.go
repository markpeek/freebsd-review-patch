// Package review runs optional headless code reviews of prepared artifacts.
package review

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/markpeek/freebsd-review-patch/internal/prepare"
)

//go:embed schema.json
var schema string

type Finding struct {
	Priority    string `json:"priority"`
	Title       string `json:"title"`
	Path        string `json:"path"`
	StartLine   int    `json:"start_line"`
	EndLine     int    `json:"end_line"`
	Side        string `json:"side"`
	Description string `json:"description"`
	Evidence    string `json:"evidence"`
	Suggestion  string `json:"suggestion"`
	// Security marks a security-relevant defect in lines the patch adds.
	Security bool `json:"security"`
}

type Report struct {
	Summary       string    `json:"summary"`
	Findings      []Finding `json:"findings"`
	SecurityNotes []string  `json:"security_notes"`
	Validation    []string  `json:"validation"`
	Limitations   []string  `json:"limitations"`
	// Unanchored holds findings whose path or lines are not in a patch
	// hunk. The helper moves them here rather than discarding the review;
	// the reviewer never supplies this field.
	Unanchored []Finding `json:"unanchored_findings,omitempty"`
}

// securityPrefix marks a security-relevant finding title, as the shared
// review guidance requires.
const securityPrefix = "Security:"

// securityTitle reports whether a title is marked security-relevant, also
// when the reviewer varies the case or wraps the word in markup or brackets.
func securityTitle(title string) bool {
	word := strings.ToLower(strings.TrimLeft(title, " \t*_`[("))
	if !strings.HasPrefix(word, "security") {
		return false
	}
	rest := strings.TrimPrefix(word, "security")
	return rest == "" || !unicode.IsLetter([]rune(rest)[0])
}

// SecurityCount counts security-relevant findings and notes. A report with any
// must not be posted publicly as is.
func (r *Report) SecurityCount() int {
	count := len(r.SecurityNotes)
	for _, finding := range append(append([]Finding(nil), r.Findings...), r.Unanchored...) {
		if finding.Security {
			count++
		}
	}
	return count
}

func readFile(name string, limit int64) ([]byte, error) {
	file, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("review artifact exceeds max-bytes")
	}
	return data, nil
}

func requiredObject(data []byte, keys ...string) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if len(fields) != len(keys) {
		return errors.New("review output has missing or unexpected fields")
	}
	for _, key := range keys {
		value, exists := fields[key]
		if !exists || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return fmt.Errorf("missing review field %s", key)
		}
	}
	return nil
}

func parseReport(data []byte, m *prepare.Manifest, maxBytes int64) (*Report, error) {
	if err := requiredObject(data, "summary", "findings", "security_notes", "validation", "limitations"); err != nil {
		return nil, err
	}
	var report Report
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&report); err != nil {
		return nil, fmt.Errorf("invalid findings JSON: %w", err)
	}
	if strings.TrimSpace(report.Summary) == "" || report.Findings == nil || report.SecurityNotes == nil || report.Validation == nil || report.Limitations == nil {
		return nil, errors.New("review output requires a summary and non-null findings, security_notes, validation, and limitations arrays")
	}
	filesJSON, err := readFile(m.Files, maxBytes)
	if err != nil {
		return nil, err
	}
	var files []struct {
		Path    string `json:"path"`
		OldPath string `json:"old_path"`
	}
	if err := json.Unmarshal(filesJSON, &files); err != nil {
		return nil, fmt.Errorf("read changed-file list: %w", err)
	}
	if len(files) != m.FileCount || len(files) == 0 {
		return nil, errors.New("changed-file list does not match the manifest")
	}
	changed := make(map[string]bool)
	for _, file := range files {
		changed[file.Path] = true
		if file.OldPath != "" {
			changed[file.OldPath] = true
		}
	}
	var raw struct {
		Findings []json.RawMessage `json:"findings"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	patch, err := readFile(m.Patch, maxBytes)
	if err != nil {
		return nil, err
	}
	hunks := parseHunks(string(patch), m.Strip)
	var anchored []Finding
	for i, finding := range report.Findings {
		if err := requiredObject(raw.Findings[i], "priority", "title", "path", "start_line", "end_line", "side", "description", "evidence", "suggestion", "security"); err != nil {
			return nil, err
		}
		if finding.Priority != "P0" && finding.Priority != "P1" && finding.Priority != "P2" && finding.Priority != "P3" {
			return nil, errors.New("invalid finding priority")
		}
		// Reviewers sometimes cite the absolute path they read; keep the
		// finding by making a path inside the checkout or workspace relative.
		for _, root := range []string{m.Baseline.Root, m.Workspace} {
			if root != "" && strings.HasPrefix(finding.Path, root+"/") {
				finding.Path = strings.TrimPrefix(finding.Path, root+"/")
				break
			}
		}
		if finding.Path == "" || finding.Path == "." || finding.Path == ".." || path.IsAbs(finding.Path) || path.Clean(finding.Path) != finding.Path || strings.HasPrefix(finding.Path, "../") {
			return nil, errors.New("finding must reference a repository-relative path")
		}
		if finding.StartLine < 1 || finding.EndLine < finding.StartLine || (finding.Side != "new" && finding.Side != "old") {
			return nil, errors.New("finding has an invalid line range or patch side")
		}
		if strings.TrimSpace(finding.Title) == "" || strings.TrimSpace(finding.Description) == "" || strings.TrimSpace(finding.Evidence) == "" {
			return nil, errors.New("finding requires a title, description, and evidence")
		}
		// Either marker makes the finding security-relevant; keep both in
		// step so the saved findings and the rendered title agree.
		if securityTitle(finding.Title) {
			finding.Security = true
		} else if finding.Security {
			finding.Title = securityPrefix + " " + finding.Title
		}
		// A wrong line number or an unchanged file must not discard the
		// whole review: keep the finding, marked as not anchored.
		if changed[finding.Path] && inHunk(hunks[finding.Side][finding.Path], finding.StartLine, finding.EndLine) {
			anchored = append(anchored, finding)
		} else {
			report.Unanchored = append(report.Unanchored, finding)
		}
	}
	report.Findings = anchored
	if report.Findings == nil {
		report.Findings = []Finding{}
	}
	for _, list := range [][]string{report.SecurityNotes, report.Validation, report.Limitations} {
		for _, item := range list {
			if strings.TrimSpace(item) == "" {
				return nil, errors.New("security note, validation, and limitation entries must not be empty")
			}
		}
	}
	rank := map[string]int{"P0": 0, "P1": 1, "P2": 2, "P3": 3}
	for _, list := range [][]Finding{report.Findings, report.Unanchored} {
		sort.SliceStable(list, func(i, j int) bool { return rank[list[i].Priority] < rank[list[j].Priority] })
	}
	return &report, nil
}

func writeFinding(out *strings.Builder, heading string, finding Finding, note string) {
	fmt.Fprintf(out, "%s [%s] %s\n\n%s:%d-%d (%s side%s)\n\n%s\n\nEvidence: %s\n\n", heading, finding.Priority, finding.Title, finding.Path, finding.StartLine, finding.EndLine, finding.Side, note, finding.Description, finding.Evidence)
	if finding.Suggestion != "" {
		out.WriteString("Suggested correction: " + finding.Suggestion + "\n\n")
	}
}

// hunkSummary lists the line ranges of each patch hunk, so a reviewer can
// place findings where the helper can anchor them.
func hunkSummary(patch string, strip int) string {
	hunks := parseHunks(patch, strip)
	var lines []string
	for _, side := range []string{"new", "old"} {
		var paths []string
		for p := range hunks[side] {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		for _, p := range paths {
			var ranges []string
			for _, r := range hunks[side][p] {
				if r.last >= r.first {
					ranges = append(ranges, fmt.Sprintf("%d-%d", r.first, r.last))
				}
			}
			if len(ranges) > 0 {
				lines = append(lines, fmt.Sprintf("- %s side %s: %s", side, p, strings.Join(ranges, ", ")))
			}
		}
	}
	return strings.Join(lines, "\n")
}

// lineRange is an inclusive range of lines on one side of a patch.
type lineRange struct{ first, last int }

var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// parseHunks maps side ("old" or "new") and repository path to the line
// ranges the patch covers. Missing sides and files without textual hunks have
// no ranges, so findings cannot reference lines on them.
func parseHunks(patch string, strip int) map[string]map[string][]lineRange {
	out := map[string]map[string][]lineRange{"old": {}, "new": {}}
	var oldPath, newPath string
	var remainOld, remainNew int
	name := func(header string) string {
		header, _, _ = strings.Cut(header, "\t")
		if strings.HasPrefix(header, `"`) {
			var err error
			header, err = strconv.Unquote(header)
			if err != nil {
				return ""
			}
		}
		if header == "/dev/null" {
			return ""
		}
		for i := 0; i < strip; i++ {
			_, rest, ok := strings.Cut(header, "/")
			if !ok {
				return ""
			}
			header = rest
		}
		return header
	}
	for _, line := range strings.Split(patch, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if remainOld > 0 || remainNew > 0 {
			switch {
			case strings.HasPrefix(line, "-"):
				remainOld--
			case strings.HasPrefix(line, "+"):
				remainNew--
			case strings.HasPrefix(line, `\`):
			default:
				remainOld--
				remainNew--
			}
			continue
		}
		switch {
		case strings.HasPrefix(line, "diff --git "):
			oldPath, newPath = "", ""
		case strings.HasPrefix(line, "--- "):
			oldPath = name(strings.TrimPrefix(line, "--- "))
		case strings.HasPrefix(line, "+++ "):
			newPath = name(strings.TrimPrefix(line, "+++ "))
		default:
			match := hunkHeader.FindStringSubmatch(line)
			if match == nil {
				continue
			}
			num := func(s string, def int) int {
				if s == "" {
					return def
				}
				n, _ := strconv.Atoi(s)
				return n
			}
			oldStart, oldCount := num(match[1], 0), num(match[2], 1)
			newStart, newCount := num(match[3], 0), num(match[4], 1)
			remainOld, remainNew = oldCount, newCount
			if oldPath != "" {
				out["old"][oldPath] = append(out["old"][oldPath], lineRange{oldStart, oldStart + oldCount - 1})
			}
			if newPath != "" {
				out["new"][newPath] = append(out["new"][newPath], lineRange{newStart, newStart + newCount - 1})
			}
		}
	}
	return out
}

// inHunk reports whether [start, end] lies within one hunk. Missing ranges
// cannot establish a valid finding location and are rejected.
func inHunk(ranges []lineRange, start, end int) bool {
	for _, r := range ranges {
		if start >= r.first && end <= r.last {
			return true
		}
	}
	return false
}

func renderReport(m *prepare.Manifest, report *Report) string {
	var out strings.Builder
	fmt.Fprintf(&out, "# FreeBSD code review\n\nReview: %s\n\n", m.Review.URL)
	if m.Review.DiffID != "" {
		fmt.Fprintf(&out, "Differential diff: %s\n\n", m.Review.DiffID)
	} else {
		fmt.Fprintf(&out, "PR base: %s\n\nPR head: %s\n\n", m.Review.Base, m.Review.Head)
	}
	fmt.Fprintf(&out, "Baseline: %s (%s, local changes: %t)\n\nPatch SHA-256: %s\n\nApplicability: %s\n\n", m.Baseline.Head, m.Baseline.Branch, m.Baseline.Dirty, m.SHA256, m.Applicability)
	if report.SecurityCount() > 0 {
		out.WriteString("> **Not for public posting as is.** This report has security-relevant\n" +
			"> findings (titles starting with `" + securityPrefix + "`) or security notes.\n" +
			"> Keep them out of public reviews, pull requests, and commit messages.\n" +
			"> Defects in code the tree already contains belong to the FreeBSD\n" +
			"> Security Team (secteam@FreeBSD.org).\n\n")
	}
	out.WriteString(report.Summary + "\n\n")
	if len(report.Findings) == 0 && len(report.Unanchored) == 0 {
		out.WriteString("No actionable defects were reported.\n\n")
	}
	for _, finding := range report.Findings {
		writeFinding(&out, "##", finding, "")
	}
	if len(report.Unanchored) > 0 {
		out.WriteString("## Findings outside the patch hunks\n\n" +
			"The reviewer placed these findings in unchanged files or outside the\n" +
			"patch hunks on the stated side, so they could not be anchored to the\n" +
			"patch. The line numbers may be wrong; check each location first.\n\n")
		for _, finding := range report.Unanchored {
			writeFinding(&out, "###", finding, ", not in a patch hunk")
		}
	}
	for _, section := range []struct {
		name  string
		items []string
	}{{"Security notes on existing code", report.SecurityNotes}, {"Validation", report.Validation}, {"Limitations", report.Limitations}, {"Preparation warnings", m.Warnings}} {
		if len(section.items) > 0 {
			out.WriteString("## " + section.name + "\n\n")
			for _, item := range section.items {
				out.WriteString("- " + item + "\n")
			}
			out.WriteByte('\n')
		}
	}
	return out.String()
}
