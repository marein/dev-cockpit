package web

import (
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/settings"
	"github.com/marein/dev-cockpit/internal/tmux"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// The switch and the number are two keys, so off and on again keeps the
// number. A key at its default is deleted, so a new default reaches every
// install that never chose.
type pasteTarget struct {
	key      string
	charsKey string
	field    string
	def      int
	max      int
}

// The threshold counts characters, the limit bytes. A text has at least as
// many bytes as characters, so above the limit the limit always triggers
// first. Below the floor a pasted link or command line would become a file.
var (
	assistantPaste = pasteTarget{
		key: "assistant-paste-file", charsKey: "assistant-paste-file-chars", field: "paste_assistant",
		def: 7500, max: assistant.MaxPromptBytes,
	}
	coderPaste = pasteTarget{
		key: "coder-paste-file", charsKey: "coder-paste-file-chars", field: "paste_coder",
		def: 7500, max: tmux.MaxPasteBytes,
	}
)

const pasteCharsMin = 500

// chars is zero while off. A stored number out of bounds, only possible by
// hand, reads as the default.
func (t pasteTarget) chars(store *settings.Store) int {
	if store == nil {
		return t.def
	}
	if store.Get(t.key) == "off" {
		return 0
	}
	return t.stored(store)
}

func (t pasteTarget) stored(store *settings.Store) int {
	n, err := strconv.Atoi(store.Get(t.charsKey))
	if err != nil || n < pasteCharsMin || n > t.max {
		return t.def
	}
	return n
}

func (t pasteTarget) form(store *settings.Store) render.PasteSetting {
	return render.PasteSetting{
		On:      store.Get(t.key) != "off",
		Chars:   strconv.Itoa(t.stored(store)),
		Min:     pasteCharsMin,
		Max:     t.max,
		Default: t.def,
	}
}

// The hidden field before the checkbox posts an unticked box. A form that
// posts neither field, one loaded before the setting existed, leaves it alone.
func (t pasteTarget) posted(c *gin.Context, store *settings.Store) (render.PasteSetting, bool) {
	switches := c.PostFormArray(t.field)
	chars, posted := c.GetPostForm(t.field + "_chars")
	form := t.form(store)
	if len(switches) == 0 && !posted {
		return form, false
	}
	if len(switches) > 0 {
		form.On = switches[len(switches)-1] == "1"
	}
	if posted {
		form.Chars = strings.TrimSpace(chars)
		if n, err := strconv.Atoi(form.Chars); err != nil || n < pasteCharsMin || n > t.max {
			form.Chars = cutEcho(form.Chars)
			form.Error = "Between " + strconv.Itoa(pasteCharsMin) + " and " + strconv.Itoa(t.max) + " characters."
		}
	}
	return form, true
}

// A refused value is shown again, a number needs no more than 20 characters.
func cutEcho(value string) string {
	n := 0
	for i := range value {
		if n == 20 {
			return value[:i]
		}
		n++
	}
	return value
}

func (t pasteTarget) store(store *settings.Store, form render.PasteSetting) {
	if form.On {
		store.Delete(t.key)
	} else {
		store.Set(t.key, "off")
	}
	if n, _ := strconv.Atoi(form.Chars); n == t.def {
		store.Delete(t.charsKey)
		return
	}
	store.Set(t.charsKey, form.Chars)
}

// coderPasteFile is empty for a guest, who uploads nothing.
func (s *Server) coderPasteFile(acc render.Access) render.PasteFile {
	if acc.Guest {
		return render.PasteFile{}
	}
	return render.PasteFile{Chars: coderPaste.chars(s.settings), MaxBytes: tmux.MaxPasteBytes}
}
