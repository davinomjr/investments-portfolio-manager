package testfixture

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Patterns run over whole-file contents so multi-line statements match.
// The description key pattern also matches inside escaped Go strings.
var violationPatterns = []*regexp.Regexp{
	regexp.MustCompile("(?i)insert\\b[^;\"`]*?\\binto\\s+\\\\?[\"`\\[]?transactions\\b"),
	regexp.MustCompile("(?i)update\\s+\\\\?[\"`\\[]?transactions\\b[^;\"`]*\\bdescription"),
	regexp.MustCompile(`\\?"description(?:_raw|Raw)?\\?"\s*:\s*\\?"`),
	regexp.MustCompile("\"?(?:Description|DescriptionRaw)\"?:\\s*[\"`]"),
}

// FindViolations returns "path:line" for each cashflow_*_test.go file under
// root that writes a transaction description without the fixture helper.
func FindViolations(root string) ([]string, error) {
	var violations []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		name := info.Name()
		if !strings.HasPrefix(name, "cashflow_") || !strings.HasSuffix(name, "_test.go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		lines := map[int]bool{}
		for _, re := range violationPatterns {
			for _, loc := range re.FindAllIndex(data, -1) {
				lines[1+bytes.Count(data[:loc[0]], []byte("\n"))] = true
			}
		}
		sorted := make([]int, 0, len(lines))
		for line := range lines {
			sorted = append(sorted, line)
		}
		sort.Ints(sorted)
		for _, line := range sorted {
			violations = append(violations, fmt.Sprintf("%s:%d", path, line))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return violations, nil
}
