package cli

import (
	"slices"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/slack"
	"github.com/marein/dev-cockpit/internal/telegram"
	"github.com/marein/dev-cockpit/internal/web"
)

func TestDisabledChatPlatforms(t *testing.T) {
	for _, tt := range []struct {
		name     string
		disabled []string
		want     []string
	}{
		{"none off", nil, []string{"slack", "telegram"}},
		{"slack off", []string{"slack"}, []string{"telegram"}},
		{"telegram off", []string{"telegram"}, []string{"slack"}},
		{"both off", []string{"slack", "telegram"}, nil},
		{"unknown", []string{"unknown"}, []string{"slack", "telegram"}},
		{"mixed", []string{"unknown", "slack"}, []string{"telegram"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			bots := newChatBots(t.TempDir(), true, tt.disabled, &web.Server{}, &assistant.Service{}, nil)
			var got []string
			for _, bot := range bots {
				switch bot.(type) {
				case *slack.Service:
					got = append(got, "slack")
				case *telegram.Service:
					got = append(got, "telegram")
				default:
					t.Fatalf("unexpected bot %T", bot)
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("bots to start %v, want %v", got, tt.want)
			}
		})
	}
}
