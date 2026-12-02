package host

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	workspaceSearchMaxMatches        = 500
	workspaceSearchMaxFiles          = 150
	workspaceSearchMaxMatchesPerFile = 50
	workspaceSearchMaxFileBytes      = 512 * 1024
	workspaceSearchMaxSnippetRunes   = 220
)

// Traversal budget: the matcher result limits above only bound matches, so a
// query with few hits in a huge tree would otherwise read every file. Overridable
// in tests.
var (
	workspaceSearchMaxScanFiles = 20000
	workspaceSearchMaxScanBytes = int64(200 << 20)
)

var workspaceSearchSkipFiles = map[string]bool{
	".DS_Store": true,
	"Thumbs.db": true,
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

func compileSearchMatcher(query string, opts WorkspaceSearchOptions) (*regexp.Regexp, error) {
	pattern := query
	if !opts.Regex {
		pattern = regexp.QuoteMeta(query)
	}
	if opts.WholeWord {
		pattern = `\b(?:` + pattern + `)\b`
	}
	if !opts.CaseSensitive {
		pattern = `(?i)` + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, fmt.Errorf("正则表达式无效：%w", err)
	}
	return re, nil
}

// parseGlobPatterns splits a comma/semicolon-separated pattern string into
// normalized slash-delimited patterns.
func parseGlobPatterns(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';'
	})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
		p = strings.TrimPrefix(p, "./")
		p = strings.TrimPrefix(p, "/")
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// globToRegexp converts a VS Code-like glob (supporting *, ?, **) into a regexp.
func globToRegexp(pattern string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("(?i)^")
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		switch c {
		case '*':
			if i+1 < len(pattern) && pattern[i+1] == '*' {
				i++
				if i+1 < len(pattern) && pattern[i+1] == '/' {
					i++
					b.WriteString("(?:.*/)?")
				} else {
					b.WriteString(".*")
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return nil
	}
	return re
}

type compiledGlob struct {
	hasSlash bool
	re       *regexp.Regexp
}

func compileGlobs(raw string) []compiledGlob {
	patterns := parseGlobPatterns(raw)
	if len(patterns) == 0 {
		return nil
	}
	out := make([]compiledGlob, 0, len(patterns))
	for _, p := range patterns {
		// Allow plain directory or fragment like "web" or "*.ts"
		hasSlash := strings.Contains(p, "/")
		re := globToRegexp(p)
		if re != nil {
			out = append(out, compiledGlob{hasSlash: hasSlash, re: re})
		}
		// If a pattern has no wildcards and looks like a path prefix/segment (e.g. "web/src"),
		// also match anything underneath it.
		if !strings.ContainsAny(p, "*?") {
			subRe := globToRegexp(strings.TrimSuffix(p, "/") + "/**")
			if subRe != nil {
				out = append(out, compiledGlob{hasSlash: true, re: subRe})
			}
		}
	}
	return out
}

func matchesAnyGlob(relSlash string, globs []compiledGlob) bool {
	base := path.Base(relSlash)
	for _, g := range globs {
		if g.hasSlash {
			if g.re.MatchString(relSlash) {
				return true
			}
		} else {
			if g.re.MatchString(base) || g.re.MatchString(relSlash) {
				return true
			}
		}
	}
	return false
}

// buildMatchSnippet trims leading indentation and windows long lines around
// the matched byte range [matchStart, matchEnd], returning exact UTF-16 offsets.
func buildMatchSnippet(line string, matchStart, matchEnd int) (snippet string, startUTF16, endUTF16 int) {
	// Trim leading spaces/tabs while never trimming past matchStart.
	leadBytes := 0
	for leadBytes < matchStart && (line[leadBytes] == ' ' || line[leadBytes] == '\t') {
		leadBytes++
	}
	trimmed := line[leadBytes:]
	mStart := matchStart - leadBytes
	mEnd := matchEnd - leadBytes
	if mStart < 0 {
		mStart = 0
	}
	if mEnd < mStart {
		mEnd = mStart
	}

	// Trim trailing spaces/tabs while never trimming before mEnd.
	trimmedRight := strings.TrimRight(trimmed, " \t")
	if len(trimmedRight) >= mEnd {
		trimmed = trimmedRight
	}

	runeCount := utf8.RuneCountInString(trimmed)
	if runeCount <= workspaceSearchMaxSnippetRunes {
		return trimmed, utf16Len(trimmed[:mStart]), utf16Len(trimmed[:mEnd])
	}

	// Window around match for very long lines (e.g. minified code).
	runes := []rune(trimmed)
	startRune := utf8.RuneCountInString(trimmed[:mStart])
	endRune := utf8.RuneCountInString(trimmed[:mEnd])

	const leftContext = 48
	winStart := startRune - leftContext
	if winStart < 0 {
		winStart = 0
	}
	winEnd := winStart + workspaceSearchMaxSnippetRunes
	if winEnd > len(runes) {
		winEnd = len(runes)
		winStart = winEnd - workspaceSearchMaxSnippetRunes
		if winStart < 0 {
			winStart = 0
		}
	}
	if endRune > winEnd {
		endRune = winEnd
	}

	var b strings.Builder
	prefixAdded := 0
	if winStart > 0 {
		b.WriteRune('…')
		prefixAdded = 1
	}
	windowStr := string(runes[winStart:winEnd])
	b.WriteString(windowStr)
	if winEnd < len(runes) {
		b.WriteRune('…')
	}

	relStartRune := startRune - winStart
	relEndRune := endRune - winStart
	if relStartRune < 0 {
		relStartRune = 0
	}
	if relEndRune < relStartRune {
		relEndRune = relStartRune
	}
	if relEndRune > len(runes)-winStart {
		relEndRune = len(runes) - winStart
	}
	preMatch := string(runes[winStart : winStart+relStartRune])
	matchStr := string(runes[winStart+relStartRune : winStart+relEndRune])
	sOff := prefixAdded + utf16Len(preMatch)
	eOff := sOff + utf16Len(matchStr)
	return b.String(), sOff, eOff
}

func searchWorkspaceContent(ctx context.Context, root, query string, opts WorkspaceSearchOptions) (WorkspaceSearchResult, error) {
	empty := WorkspaceSearchResult{Files: []WorkspaceSearchFile{}}
	if query == "" {
		return empty, nil
	}
	dir := expandHome(strings.TrimSpace(root))
	if dir == "" {
		return empty, errors.New("未指定工作目录")
	}
	cleanRoot, err := filepath.Abs(filepath.Clean(dir))
	if err != nil {
		return empty, err
	}
	// WalkDir lstat's its root and never follows a symlinked root, which would
	// yield zero results when cwd itself is a link. Resolve it once; symlinks
	// inside the tree are still skipped below.
	if resolved, evalErr := filepath.EvalSymlinks(cleanRoot); evalErr == nil {
		cleanRoot = resolved
	}
	st, err := os.Stat(cleanRoot)
	if err != nil || !st.IsDir() {
		return empty, fmt.Errorf("工作目录不存在：%s", cleanRoot)
	}

	re, err := compileSearchMatcher(query, opts)
	if err != nil {
		return empty, err
	}
	includeGlobs := compileGlobs(opts.Include)
	excludeGlobs := compileGlobs(opts.Exclude)

	res := WorkspaceSearchResult{
		Files: make([]WorkspaceSearchFile, 0, 16),
	}

	errStop := errors.New("search limit reached")
	scannedFiles := 0
	scannedBytes := int64(0)

	walkErr := filepath.WalkDir(cleanRoot, func(fullPath string, d fs.DirEntry, err error) error {
		if ctx != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return nil
		}
		if fullPath == cleanRoot {
			return nil
		}

		name := d.Name()
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if workspaceSkipDirs[name] {
				return filepath.SkipDir
			}
			return nil
		}
		if workspaceSearchSkipFiles[name] {
			return nil
		}

		rel, relErr := filepath.Rel(cleanRoot, fullPath)
		if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return nil
		}
		relSlash := filepath.ToSlash(rel)

		if len(includeGlobs) > 0 && !matchesAnyGlob(relSlash, includeGlobs) {
			return nil
		}
		if len(excludeGlobs) > 0 && matchesAnyGlob(relSlash, excludeGlobs) {
			return nil
		}

		info, infoErr := d.Info()
		if infoErr != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > workspaceSearchMaxFileBytes {
			return nil
		}

		scannedFiles++
		scannedBytes += info.Size()
		if scannedFiles > workspaceSearchMaxScanFiles || scannedBytes > workspaceSearchMaxScanBytes {
			res.Truncated = true
			return errStop
		}

		data, readErr := os.ReadFile(fullPath)
		if readErr != nil || len(data) == 0 {
			return nil
		}
		sample := data
		if len(sample) > 8192 {
			sample = sample[:8192]
		}
		if bytes.IndexByte(sample, 0) >= 0 || !utf8.Valid(data) {
			return nil
		}

		// Quick pre-check on whole file before splitting into lines.
		if !re.Match(data) {
			return nil
		}

		lines := strings.Split(string(data), "\n")
		fileMatches := make([]WorkspaceSearchMatch, 0, 4)
		for idx, rawLine := range lines {
			line := strings.TrimSuffix(rawLine, "\r")
			loc := re.FindStringIndex(line)
			if loc == nil {
				continue
			}
			// Guard against zero-length regex matches (e.g. `^` or `.*`) causing useless noise:
			// still report line once at loc[0] with length loc[1]-loc[0].
			col := utf16Len(line[:loc[0]]) + 1
			matchLen := utf16Len(line[loc[0]:loc[1]])
			snippet, startOff, endOff := buildMatchSnippet(line, loc[0], loc[1])
			fileMatches = append(fileMatches, WorkspaceSearchMatch{
				Line:   idx + 1,
				Column: col,
				Length: matchLen,
				Start:  startOff,
				End:    endOff,
				Text:   snippet,
			})
			res.TotalMatches++
			if len(fileMatches) >= workspaceSearchMaxMatchesPerFile {
				res.Truncated = true
				break
			}
			if res.TotalMatches >= workspaceSearchMaxMatches {
				res.Truncated = true
				break
			}
		}

		if len(fileMatches) > 0 {
			res.Files = append(res.Files, WorkspaceSearchFile{
				Path:    relSlash,
				Matches: fileMatches,
			})
			res.TotalFiles++
		}

		if res.TotalMatches >= workspaceSearchMaxMatches || res.TotalFiles >= workspaceSearchMaxFiles {
			res.Truncated = true
			return errStop
		}
		return nil
	})

	if walkErr != nil && !errors.Is(walkErr, errStop) {
		if ctx != nil && ctx.Err() != nil {
			return empty, ctx.Err()
		}
		return empty, walkErr
	}

	sort.Slice(res.Files, func(i, j int) bool {
		return strings.ToLower(res.Files[i].Path) < strings.ToLower(res.Files[j].Path)
	})
	return res, nil
}
