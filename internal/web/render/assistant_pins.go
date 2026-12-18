package render

// AssistantPinsData is the pin bar over an assistant's thread and its list:
// the pinned messages, the newest pin first. Rev is the revision of the pins
// it was rendered from, the bar pulls itself again once its thread's stream
// brings a newer one. URL is where the owner's Unpin posts, a guest's list
// has none.
type AssistantPinsData struct {
	Page
	Rev  int64
	URL  string
	Pins []AssistantPinView
}

// AssistantPinView is one pinned message: its place among the pins counted
// from the newest, who wrote it, a note's or a trigger answer's badge and
// headline in place of the author, when, its first words as plain text or the
// files it carries, and the address that lands on it in the thread.
type AssistantPinView struct {
	ID     string
	Number int
	Author string
	Note   *AssistantNoteView
	Time   string
	Text   string
	Files  []string
	URL    string
}
