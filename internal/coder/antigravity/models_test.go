package antigravity

import (
	"slices"
	"testing"
)

// The rows of `agy models` as agy 1.5.30 printed them for a logged in
// account: the slug, a tab, the display name, and the progress line on
// standard error. Only the slugs are models, in agy's order.
func TestTheModelsAreTheSlugsAgyPrints(t *testing.T) {
	out := "gemini-4-hydrogen-high\tGemini 4 Hydrogen (High)\n" +
		"gemini-4-hydrogen-xhigh\tGemini 4 Hydrogen (XHigh)\n" +
		"gemini-4-hydrogen-medium\tGemini 4 Hydrogen (Medium)\n" +
		"gemini-4-hydrogen-low\tGemini 4 Hydrogen (Low)\n"
	want := []string{"gemini-4-hydrogen-high", "gemini-4-hydrogen-xhigh", "gemini-4-hydrogen-medium", "gemini-4-hydrogen-low"}
	if got := parseModels(out); !slices.Equal(got, want) {
		t.Fatalf("models = %v, want %v", got, want)
	}
}

// The docs print the same rows with spaces, and cut the list with an
// ellipsis. Each slug counts once, and a line that is no row is none.
func TestTheModelsOfTheDocsShapeToo(t *testing.T) {
	out := "gemini-4-neon-xhigh           Gemini 4 Neon (XHigh)\n" +
		"gemini-4-neon-high            Gemini 4 Neon (High)\r\n" +
		"gemini-4-hydrogen-medium      Gemini 4 Hydrogen (Medium)\n" +
		"gemini-pro-orchestrator       Orchestrator (Neon)\n" +
		"gemini-4-neon-high            Gemini 4 Neon (High)\n" +
		"...\n" +
		"Fetching available models...\n" +
		"-x                            Dash\n" +
		"\n"
	want := []string{"gemini-4-neon-xhigh", "gemini-4-neon-high", "gemini-4-hydrogen-medium", "gemini-pro-orchestrator"}
	if got := parseModels(out); !slices.Equal(got, want) {
		t.Fatalf("models = %v, want %v", got, want)
	}
}
