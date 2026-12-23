package coder

import (
	"path"
	"slices"
	"strings"
)

// WorkdirReader is the optional capability of a coder whose CLI takes settings
// or instructions from files in the folder it runs in or in one below.
type WorkdirReader interface {
	// WorkdirFiles are the names of these files, without the hidden ones, see
	// HiddenPath.
	WorkdirFiles() []string
}

// HiddenPath answers whether rel is hidden or lies in a hidden folder. Every
// coder keeps settings, hooks and skills there (.mcp.json, .claude, .github), no
// list of them stays complete.
func HiddenPath(rel string) bool {
	return slices.ContainsFunc(strings.Split(rel, "/"), func(part string) bool { return strings.HasPrefix(part, ".") && part != "." && part != ".." })
}

// ReadsFromWorkdir answers whether c takes the file rel for its own. It ignores
// case and dots or spaces at the end, a file system may too.
func ReadsFromWorkdir(c Coder, rel string) bool {
	reader, ok := c.(WorkdirReader)
	if !ok {
		return false
	}
	name := strings.TrimRight(path.Base(rel), ". ")
	return slices.ContainsFunc(reader.WorkdirFiles(), func(own string) bool { return strings.EqualFold(own, name) })
}
