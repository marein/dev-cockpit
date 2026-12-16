package assistant

import "testing"

func TestParseVerdict(t *testing.T) {
	cases := []struct {
		answer  string
		verdict Verdict
		text    string
	}{
		{"DONE: the tests pass", VerdictDone, "the tests pass"},
		{"done - the tests pass", VerdictDone, "the tests pass"},
		{"**BLOCKED:** it needs a token", VerdictBlocked, "it needs a token"},
		{"WORKING: writing the file", VerdictWorking, "writing the file"},
		{"NOTHING", VerdictNothing, ""},
		{"nothing to report", VerdictNothing, "to report"},
		{"", VerdictNothing, ""},
		// No contract at all is not news, but it is not thrown away either.
		{"I had a look and it seems fine", VerdictWorking, "I had a look and it seems fine"},
		// A model that reasons before it judges: the note starts at the verdict.
		{
			"I will check the actual state rather than trust the summary.WORKING: Round reported clean",
			VerdictWorking, "Round reported clean",
		},
		{"Let me look first.\n\nDONE: the file is there", VerdictDone, "the file is there"},
		{"Thinking about it… BLOCKED: it needs a token", VerdictBlocked, "it needs a token"},
		{"Let me think. **DONE:** the file is there", VerdictDone, "the file is there"},
		// Prose that happens to contain a verdict word is not a verdict, in
		// lower case and in capitals: only the contract form counts.
		{"I am done thinking and it still runs", VerdictWorking, "I am done thinking and it still runs"},
		{"I am DONE with the analysis and it still runs", VerdictWorking, "I am DONE with the analysis and it still runs"},
		// NOTHING is the one verdict the contract spells bare. A check that
		// reasons first and then writes it, here glued to the sentence before
		// it, answered NOTHING, not WORKING. A real check answer.
		{
			"The coder's turn is over but its screen shows 2 background shells still running (the e2e runner). Let me verify the runner is actually alive and not hung.NOTHING The coder is not actually stuck. Its turn ended by design: the e2e runner (docker run dc-e2e node assistant.js) is running as a background shell, and the Playwright chromium processes behind it are alive and consuming CPU right now. The coder explicitly ended its turn to wait for the runner's completion notification, which will re-invoke it to summarize. Nothing is in the way, so I sent nothing; the next signal from the session buys the next check.",
			VerdictNothing,
			"The coder is not actually stuck. Its turn ended by design: the e2e runner (docker run dc-e2e node assistant.js) is running as a background shell, and the Playwright chromium processes behind it are alive and consuming CPU right now. The coder explicitly ended its turn to wait for the runner's completion notification, which will re-invoke it to summarize. Nothing is in the way, so I sent nothing; the next signal from the session buys the next check.",
		},
		// A stray NOTHING never cuts an answer that carries another verdict
		// word in capitals, that answer may be a real report whose form just
		// failed to parse.
		{"The build failed. BLOCKED on the token, NOTHING else moves it", VerdictWorking, "The build failed. BLOCKED on the token, NOTHING else moves it"},
		// The last word is the verdict, whatever capitals the thinking before
		// it held. A real check answer on an agy coder.
		{"Turn is over but tests may still run. Check screen. WORKING-type: a runner is still running in the background. NOTHING", VerdictNothing, ""},
		{"The runner still runs, so it is not BLOCKED.\n\n**NOTHING**", VerdictNothing, ""},
	}
	for _, tc := range cases {
		verdict, text := parseVerdict(tc.answer)
		if verdict != tc.verdict || text != tc.text {
			t.Errorf("%q -> %q %q, want %q %q", tc.answer, verdict, text, tc.verdict, tc.text)
		}
	}
}
