package cli

// approvalLine is what a command that asks the user first prints when the
// action waits for the approval. Without a question the command answers the
// way it answers for an action nobody has to approve.
func approvalLine(answer map[string]any) string {
	return text(answer["what"]) + " waits for the user's approval. A note lands in " + notePlace(answer) + " once they decide; do not run it again.\n"
}

// notePlace is where the note about what a command started lands: the thread of
// the assistant that ran it, or the history of a global trigger.
func notePlace(answer map[string]any) string {
	if jsonBool(answer["history"]) {
		return "your trigger's history"
	}
	return "your thread"
}
