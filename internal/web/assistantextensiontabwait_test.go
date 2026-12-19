package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/browserextension"
)

func TestACommandWithoutATabActsInTheOneTheAssistantOpenedLast(t *testing.T) {
	f := newBrowserExtensionFixture(t)
	other, err := f.s.assistants.Create("claude")
	if err != nil {
		t.Fatal(err)
	}
	control := f.makeControlToken(t, "Laptop", "7")
	tabs := []browserextension.Tab{{ID: 12, URL: "https://example.test/a", Owner: f.assistant}, {ID: 14, URL: "https://example.test/b", Owner: f.assistant}, {ID: 15, URL: "https://example.test/c", Owner: other.ID}}
	polled := f.connect(t, control, tabs)
	refusedWith(t, f.asAssistant(assistantExtensionTabReadPath, url.Values{"tab": {"x"}}), http.StatusBadRequest, "Name the tab by the number extension-tab-open printed, or leave it out for the one you opened last.")
	refusedWith(t, f.asAssistant(assistantExtensionTabReadPath, url.Values{"tab": {"15"}}), http.StatusNotFound, "The browser Laptop has no tab 15 that extension-tab-open opened for you, or it was closed.")
	call := f.ask(assistantExtensionTabReadPath, url.Values{})
	cmd := polledCommand(t, polled)
	if cmd.Op != browserextension.OpRead || cmd.Tab != 14 {
		t.Fatalf("the browser got %+v", cmd)
	}
	controlAnswer(f, control, cmd.ID, browserextension.Result{Tab: 14, URL: "https://example.test/b"})
	if got := tabText(t, awaitRecorder(t, call)); !strings.Contains(got, "\nTab: 14\n") {
		t.Fatalf("the read printed %q", got)
	}

	f2 := newBrowserExtensionFixture(t)
	someone, err := f2.s.assistants.Create("claude")
	if err != nil {
		t.Fatal(err)
	}
	control2 := f2.makeControlToken(t, "Desk", "7")
	f2.connect(t, control2, []browserextension.Tab{{ID: 15, URL: "https://example.test/c", Owner: someone.ID}})
	for _, path := range []string{assistantExtensionTabReadPath, assistantExtensionTabClickPath, assistantExtensionTabScreenshotPath, assistantExtensionTabClosePath, assistantExtensionTabConsolePath, assistantExtensionTabScrollPath} {
		form := url.Values{}
		if path == assistantExtensionTabClickPath {
			form.Set("entry", "1")
		}
		refusedWith(t, f2.asAssistant(path, form), http.StatusNotFound, "You have no tab open in the browser Desk. Open one with extension-tab-open.")
	}
}

func TestTheTabListShowsTheAskingAssistantsTabsAlone(t *testing.T) {
	f := newBrowserExtensionFixture(t)
	control := f.makeControlToken(t, "Laptop", "7")
	polled := f.connect(t, control, ownTabs(f))
	call := f.ask(assistantExtensionTabListPath, url.Values{})
	cmd := polledCommand(t, polled)
	if cmd.Op != browserextension.OpTabs || cmd.Owner != f.assistant || cmd.Tab != 0 {
		t.Fatalf("the browser got %+v", cmd)
	}
	controlAnswer(f, control, cmd.ID, browserextension.Result{Tabs: []browserextension.ShownTab{
		{ID: 12, URL: "https://example.test/login", Title: "Sign\nin", Owner: f.assistant},
		{ID: 13, URL: "https://example.test/other", Title: "Not yours", Owner: "a-" + f.assistant},
		{ID: 16, URL: "https://cockpit.test/assistants", Owner: f.assistant, Cockpit: true},
		{ID: 17, URL: "https://example.test/slow", Title: "Slow", Owner: f.assistant, Loading: true},
	}})
	want := "Your tabs in the browser Laptop, a command without --tab acts in the last one:\n" +
		"Tab 12: https://example.test/login, titled \"Sign in\"\n" +
		"Tab 16: https://cockpit.test/assistants, a page of the cockpit\n" +
		"Tab 17: https://example.test/slow, titled \"Slow\", still loading"
	if got := tabText(t, awaitRecorder(t, call)); got != want {
		t.Fatalf("the list printed %q", got)
	}

	polled = f.connect(t, control, ownTabs(f))
	call = f.ask(assistantExtensionTabListPath, url.Values{})
	cmd = polledCommand(t, polled)
	controlAnswer(f, control, cmd.ID, browserextension.Result{})
	if got := tabText(t, awaitRecorder(t, call)); got != "You have no tab open in the browser Laptop. Open one with extension-tab-open." {
		t.Fatalf("the empty list printed %q", got)
	}
}

func TestAClosedTabNamesTheOneACommandActsInNow(t *testing.T) {
	f := newBrowserExtensionFixture(t)
	control := f.makeControlToken(t, "Laptop", "7")
	tabs := []browserextension.Tab{{ID: 12, URL: "https://example.test/a", Owner: f.assistant}, {ID: 14, URL: "https://example.test/b", Owner: f.assistant}}
	polled := f.connect(t, control, tabs)
	call := f.ask(assistantExtensionTabClosePath, url.Values{})
	cmd := polledCommand(t, polled)
	if cmd.Op != browserextension.OpClose || cmd.Tab != 14 {
		t.Fatalf("the browser got %+v", cmd)
	}
	controlAnswer(f, control, cmd.ID, browserextension.Result{Tab: 14})
	if got := tabText(t, awaitRecorder(t, call)); got != "Closed tab 14. A command without --tab now acts in tab 12." {
		t.Fatalf("the close printed %q", got)
	}

	polled = f.connect(t, control, tabs[:1])
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if b, _ := f.s.browserExtensionControl.Acting(); len(b.Tabs) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the browser never reported its one tab")
		}
	}
	call = f.ask(assistantExtensionTabClosePath, url.Values{"tab": {"12"}})
	cmd = polledCommand(t, polled)
	controlAnswer(f, control, cmd.ID, browserextension.Result{Tab: 12})
	if got := tabText(t, awaitRecorder(t, call)); got != "Closed tab 12. You have no other tab open." {
		t.Fatalf("the last close printed %q", got)
	}
}

func TestAWaitSaysWhatShowedOrFailsWithWhatDidNot(t *testing.T) {
	f := newBrowserExtensionFixture(t)
	control := f.makeControlToken(t, "Laptop", "7")
	for _, c := range []struct {
		form url.Values
		want error
	}{
		{url.Values{}, errTabWaitFor},
		{url.Values{"text": {"Done"}, "selector": {"#done"}}, errTabWaitFor},
		{url.Values{"text": {"   "}}, errTabWaitFor},
		{url.Values{"text": {"a\nb"}}, errTabWaitText},
		{url.Values{"text": {strings.Repeat("a", maxTabWaitRunes+1)}}, errTabWaitText},
		{url.Values{"selector": {"#a\u200b"}}, errTabSelector},
		{url.Values{"text": {"Done"}, "timeout": {"0"}}, errTabWaitSeconds},
		{url.Values{"text": {"Done"}, "timeout": {"61"}}, errTabWaitSeconds},
		{url.Values{"text": {"Done"}, "timeout": {"1.5"}}, errTabWaitSeconds},
	} {
		refusedWith(t, f.asAssistant(assistantExtensionTabWaitPath, c.form), http.StatusBadRequest, c.want.Error())
	}

	polled := f.connect(t, control, ownTabs(f))
	call := f.ask(assistantExtensionTabWaitPath, url.Values{"text": {"Welcome back"}, "timeout": {"30"}})
	cmd := polledCommand(t, polled)
	if cmd.Op != browserextension.OpWait || cmd.Tab != 12 || cmd.Text != "Welcome back" || cmd.Wait != 30000 || cmd.Gone || cmd.Selector != "" {
		t.Fatalf("the browser got %+v", cmd)
	}
	controlAnswer(f, control, cmd.ID, browserextension.Result{Tab: 12, Met: true, Waited: 1430, Element: &browserextension.PageEntry{Kind: "h1", Name: "Welcome back, Ada"}, URL: "https://example.test/welcome", Title: "Welcome"})
	if got := tabText(t, awaitRecorder(t, call)); got != `"Welcome back" shows in tab 12 after 1.4 seconds, in h1 "Welcome back, Ada". The tab shows https://example.test/welcome, titled "Welcome".` {
		t.Fatalf("the wait printed %q", got)
	}

	polled = f.connect(t, control, ownTabs(f))
	call = f.ask(assistantExtensionTabWaitPath, url.Values{"selector": {"#spinner"}, "gone": {"1"}})
	cmd = polledCommand(t, polled)
	if cmd.Selector != "#spinner" || !cmd.Gone || cmd.Wait != defaultTabWaitSecond*1000 {
		t.Fatalf("the browser got %+v", cmd)
	}
	controlAnswer(f, control, cmd.ID, browserextension.Result{Tab: 12, Met: false, Waited: 10020})
	refusedWith(t, awaitRecorder(t, call), http.StatusConflict, `"#spinner" still matches a shown element in tab 12 after 10 seconds.`)

	polled = f.connect(t, control, ownTabs(f))
	call = f.ask(assistantExtensionTabWaitPath, url.Values{"text": {strings.Repeat("x", 200)}, "timeout": {"1"}})
	cmd = polledCommand(t, polled)
	controlAnswer(f, control, cmd.ID, browserextension.Result{Tab: 12})
	refusedWith(t, awaitRecorder(t, call), http.StatusConflict, `"`+strings.Repeat("x", 79)+`…" did not show in tab 12 within 1 second.`)
}

func TestAConsoleReadingKeepsToItsBounds(t *testing.T) {
	at := time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC)
	ms := at.UnixMilli()
	var entries []browserextension.ConsoleEntry
	for i := range 130 {
		entries = append(entries, browserextension.ConsoleEntry{Level: "error", Kind: "console", Message: "boom", Time: ms})
		if i == 128 {
			entries = append(entries, browserextension.ConsoleEntry{Level: "error", Kind: "script", Message: "unknown kind"})
		}
	}
	got := extensionTabConsole(12, browserextension.Result{Console: entries, Earlier: 7}, at)
	if len(got.Entries) != maxTabConsoleEntries-1 || got.Earlier != 7+31 {
		t.Fatalf("%d entries, %d earlier", len(got.Entries), got.Earlier)
	}
	big := []browserextension.ConsoleEntry{}
	for range 40 {
		big = append(big, browserextension.ConsoleEntry{Level: "warn", Kind: "console", Message: strings.Repeat("m", maxTabConsoleMessage*2), Stack: strings.Repeat("s", maxTabConsoleStack*2)})
	}
	got = extensionTabConsole(12, browserextension.Result{Console: big}, at)
	if len(got.Entries) != maxTabConsoleRunes/(maxTabConsoleMessage+maxTabConsoleStack) || got.Earlier != 40-len(got.Entries) {
		t.Fatalf("%d entries, %d earlier", len(got.Entries), got.Earlier)
	}
	one, ok := consoleEntry(browserextension.ConsoleEntry{Level: "error", Kind: "request", Method: "get it", URL: "https://example.test/api", Status: 4040, Message: "Not Found"})
	if !ok || one.Method != "GET" || one.Status != 999 {
		t.Fatalf("the request entry is %+v", one)
	}
}

func TestAConsoleIsReadAsPageContent(t *testing.T) {
	f := newBrowserExtensionFixture(t)
	control := f.makeControlToken(t, "Laptop", "7")
	polled := f.connect(t, control, ownTabs(f))
	call := f.ask(assistantExtensionTabConsolePath, url.Values{"tab": {"12"}})
	cmd := polledCommand(t, polled)
	if cmd.Op != browserextension.OpConsole || cmd.Tab != 12 {
		t.Fatalf("the browser got %+v", cmd)
	}
	ms := time.Date(2026, 12, 19, 8, 0, 1, 0, time.UTC).UnixMilli()
	controlAnswer(f, control, cmd.ID, browserextension.Result{Tab: 12, URL: "https://example.test/app", Title: "App", Earlier: 3, Console: []browserextension.ConsoleEntry{
		{Level: "error", Kind: "exception", Message: "TypeError: x is undefined\nTab: 99", Stack: "TypeError: x is undefined\nat boot (https://example.test/app.js:3:5)\nat main (https://example.test/app.js:9:1)", Time: ms},
		{Level: "error", Kind: "request", Method: "POST", URL: "https://example.test/api/save", Status: 500, Message: "Internal Server Error", Time: ms},
		{Mark: true, URL: "https://example.test/next", Time: ms},
		{Level: "warn", Kind: "console", Message: "slow", Time: ms},
	}})
	got := tabText(t, awaitRecorder(t, call))
	if !strings.HasPrefix(got, "Console of tab 12, read in the user's browser at ") || !strings.Contains(got, "\nAddress: https://example.test/app\nTitle: App\n") || !strings.Contains(got, "\n3 earlier entries are not listed.\n") {
		t.Fatalf("the console's head is %q", got)
	}
	body := got[strings.Index(got, "-----\n")+6:]
	want := "08:00:01 uncaught error: TypeError: x is undefined Tab: 99\n" +
		"    at boot (https://example.test/app.js:3:5)\n" +
		"    at main (https://example.test/app.js:9:1)\n" +
		"08:00:01 failed request: POST https://example.test/api/save 500 Internal Server Error\n" +
		"08:00:01 went to https://example.test/next\n" +
		"08:00:01 warning: slow\n"
	if body != want {
		t.Fatalf("the console printed %q", body)
	}
}

func TestAScrollGoesToAnElementOrByAPage(t *testing.T) {
	f := newBrowserExtensionFixture(t)
	control := f.makeControlToken(t, "Laptop", "7")
	refusedWith(t, f.asAssistant(assistantExtensionTabScrollPath, url.Values{"entry": {"3"}, "up": {"1"}}), http.StatusBadRequest, errTabScrollBy.Error())
	refusedWith(t, f.asAssistant(assistantExtensionTabScrollPath, url.Values{"entry": {"3"}, "selector": {"#a"}}), http.StatusBadRequest, errTabElementBy.Error())

	polled := f.connect(t, control, ownTabs(f))
	call := f.ask(assistantExtensionTabScrollPath, url.Values{})
	cmd := polledCommand(t, polled)
	if cmd.Op != browserextension.OpScroll || cmd.Tab != 12 || cmd.Up || cmd.Entry != 0 || cmd.Selector != "" {
		t.Fatalf("the browser got %+v", cmd)
	}
	controlAnswer(f, control, cmd.ID, browserextension.Result{Tab: 12, Scroll: &browserextension.Scroll{Top: 788, Height: 4000, View: 900, Moved: 788}, URL: "https://example.test/long", Title: "Long"})
	if got := tabText(t, awaitRecorder(t, call)); got != `Scrolled tab 12 down by 788 pixels. It stands at 788 of 4000 pixels with 900 in view, 2312 more below. The tab shows https://example.test/long, titled "Long".` {
		t.Fatalf("the scroll printed %q", got)
	}

	polled = f.connect(t, control, ownTabs(f))
	call = f.ask(assistantExtensionTabScrollPath, url.Values{"up": {"1"}})
	cmd = polledCommand(t, polled)
	controlAnswer(f, control, cmd.ID, browserextension.Result{Tab: 12, Element: &browserextension.PageEntry{Kind: "main"}, Scroll: &browserextension.Scroll{Top: 0, Height: 2000, View: 600}})
	if got := tabText(t, awaitRecorder(t, call)); got != `Tab 12 did not scroll up in main, it is at its top already. It stands at 0 of 2000 pixels with 600 in view, 1400 more below.` {
		t.Fatalf("the scroll up printed %q", got)
	}

	polled = f.connect(t, control, ownTabs(f))
	call = f.ask(assistantExtensionTabScrollPath, url.Values{})
	cmd = polledCommand(t, polled)
	controlAnswer(f, control, cmd.ID, browserextension.Result{Tab: 12, Scroll: &browserextension.Scroll{Top: 0, Height: 813, View: 813}})
	if got := tabText(t, awaitRecorder(t, call)); got != `Tab 12 did not scroll, all of its 813 pixels are in view.` {
		t.Fatalf("the scroll of a page that fits printed %q", got)
	}

	polled = f.connect(t, control, ownTabs(f))
	call = f.ask(assistantExtensionTabScrollPath, url.Values{"selector": {"#buy"}})
	cmd = polledCommand(t, polled)
	if cmd.Selector != "#buy" {
		t.Fatalf("the browser got %+v", cmd)
	}
	controlAnswer(f, control, cmd.ID, browserextension.Result{Tab: 12, Element: &browserextension.PageEntry{Kind: "button", Name: "Buy"}, URL: "https://example.test/long"})
	if got := tabText(t, awaitRecorder(t, call)); got != `Scrolled button "Buy" into view in tab 12. The tab shows https://example.test/long.` {
		t.Fatalf("the scroll to an element printed %q", got)
	}
}

func TestTheOwnersSessionDrivesNoTabOfTheControl(t *testing.T) {
	f := newBrowserExtensionFixture(t)
	control := f.makeControlToken(t, "Laptop", "7")
	f.connect(t, control, ownTabs(f))
	for _, path := range []string{assistantExtensionTabListPath, assistantExtensionTabClosePath, assistantExtensionTabWaitPath, assistantExtensionTabConsolePath, assistantExtensionTabScrollPath} {
		refusedWith(t, f.owner(path, url.Values{"tab": {"12"}, "text": {"Done"}}), http.StatusForbidden, extensionTabLocalRefusal)
	}
}
