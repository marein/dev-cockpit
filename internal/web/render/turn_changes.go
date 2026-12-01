package render

import (
	"fmt"
	"sort"
	"strings"

	"github.com/marein/dev-cockpit/internal/turndiff"
)

// ChatChangesView is the fold under a job's report that lists what its coder
// changed in that leg. URL serves the tree, which loads when the fold opens.
type ChatChangesView struct {
	URL string
	turndiff.Summary
}

// Line is how many files the fold holds.
func (v ChatChangesView) Line() string {
	more := ""
	if v.Cut {
		more = " or more"
	}
	if v.Files == 1 && !v.Cut {
		return "1 file changed"
	}
	return fmt.Sprintf("%d%s files changed", v.Files, more)
}

// TurnChangesView is assistant_turn_changes.gohtml, the tree of a turn.
// Hidden counts the files the turn counted but does not list, never below
// zero for a turn kept without its count.
type TurnChangesView struct {
	Nodes  []TurnNode
	Hidden int
}

// TurnNode is a folder with what is below it, its counts summed, or a file
// with its status and diff. A folder holding one folder alone stands as one
// row named by both.
type TurnNode struct {
	Name     string
	Path     string
	Folder   bool
	Children []TurnNode
	Status   string
	Letter   string
	From     string
	Added    int
	Removed  int
	Lines    []TurnLine
	Note     string
}

// TurnLine is one line of a file's diff, Kind its mark: hunk, add, del, ctx
// or meta.
type TurnLine struct {
	Kind string
	Text string
}

var turnStatus = map[string]string{"A": "added", "M": "modified", "D": "deleted", "R": "renamed", "C": "copied", "T": "type changed"}

// NewTurnChangesView builds the tree of a turn: folders first, then files,
// each by name.
func NewTurnChangesView(turn turndiff.Turn) TurnChangesView {
	root := &TurnNode{Folder: true}
	for _, f := range turn.Files {
		parts := strings.Split(f.Path, "/")
		at := root
		for i, part := range parts[:len(parts)-1] {
			at = folder(at, part, strings.Join(parts[:i+1], "/"))
		}
		at.Children = append(at.Children, fileNode(f, parts[len(parts)-1]))
	}
	sum(root)
	return TurnChangesView{Nodes: compact(root.Children), Hidden: max(0, turn.Summary.Files-len(turn.Files))}
}

func folder(parent *TurnNode, name, path string) *TurnNode {
	for i := range parent.Children {
		if parent.Children[i].Folder && parent.Children[i].Name == name {
			return &parent.Children[i]
		}
	}
	parent.Children = append(parent.Children, TurnNode{Name: name, Path: path, Folder: true})
	return &parent.Children[len(parent.Children)-1]
}

func fileNode(f turndiff.File, name string) TurnNode {
	node := TurnNode{Name: name, Path: f.Path, From: f.From, Status: turnStatus[f.Status], Letter: f.Status, Added: f.Added, Removed: f.Removed}
	if node.Status == "" {
		node.Status, node.Letter = "changed", "?"
	}
	for _, line := range strings.SplitAfter(f.Patch, "\n") {
		line = strings.TrimSuffix(line, "\n")
		if line == "" {
			continue
		}
		node.Lines = append(node.Lines, TurnLine{Kind: lineKind(line), Text: line})
	}
	switch {
	case f.Binary:
		node.Note = "Binary file, no diff shown."
	case f.Cut && len(node.Lines) == 0:
		node.Note = "The diff is too large to keep."
	case f.Cut:
		node.Note = "The diff is cut here, it is too large to keep whole."
	case len(node.Lines) == 0 && f.Status == "R":
		node.Note = "Renamed, the content did not change."
	case len(node.Lines) == 0:
		node.Note = "No line changed."
	}
	return node
}

func lineKind(line string) string {
	switch line[0] {
	case '@':
		return "hunk"
	case '+':
		return "add"
	case '-':
		return "del"
	case ' ':
		return "ctx"
	}
	return "meta"
}

func sum(node *TurnNode) {
	if !node.Folder {
		return
	}
	node.Added, node.Removed = 0, 0
	for i := range node.Children {
		sum(&node.Children[i])
		node.Added += node.Children[i].Added
		node.Removed += node.Children[i].Removed
	}
	sort.SliceStable(node.Children, func(i, j int) bool {
		a, b := node.Children[i], node.Children[j]
		if a.Folder != b.Folder {
			return a.Folder
		}
		return a.Name < b.Name
	})
}

func compact(nodes []TurnNode) []TurnNode {
	for i := range nodes {
		for nodes[i].Folder && len(nodes[i].Children) == 1 && nodes[i].Children[0].Folder {
			only := nodes[i].Children[0]
			nodes[i].Name += "/" + only.Name
			nodes[i].Path = only.Path
			nodes[i].Children = only.Children
		}
		nodes[i].Children = compact(nodes[i].Children)
	}
	return nodes
}
