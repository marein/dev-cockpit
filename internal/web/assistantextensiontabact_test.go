package web

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/browserextension"
)

func controlPictureAnswer(t *testing.T, f *browserExtensionFixture, token, id string, result browserextension.Result, picture []byte) *httptest.ResponseRecorder {
	t.Helper()
	raw, _ := json.Marshal(result)
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	_ = w.WriteField("id", id)
	_ = w.WriteField("result", string(raw))
	part, err := w.CreateFormFile("picture", "tab.png")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(picture)
	_ = w.Close()
	return api(f, http.MethodPost, browserExtensionControlPath+"/answer", token, &body, w.FormDataContentType())
}

func ownTabs(f *browserExtensionFixture) []browserextension.Tab {
	return []browserextension.Tab{{ID: 12, URL: "https://example.test/login", Owner: f.assistant}}
}

func TestAClickNamesItsElementAndAnswersWhereTheTabStands(t *testing.T) {
	f := newBrowserExtensionFixture(t)
	control := f.makeControlToken(t, "Laptop", "7")
	polled := f.connect(t, control, ownTabs(f))
	for _, bad := range []url.Values{
		{"tab": {"12"}},
		{"tab": {"12"}, "entry": {"2"}, "selector": {"#go"}},
		{"tab": {"12"}, "entry": {"0"}},
		{"tab": {"12"}, "entry": {"301"}},
		{"tab": {"12"}, "selector": {"a\nb"}},
		{"tab": {"12"}, "selector": {"#go\u200b"}},
		{"tab": {"12"}, "selector": {strings.Repeat("a", maxTabSelectorBytes+1)}},
	} {
		if rec := f.asAssistant(assistantExtensionTabClickPath, bad); rec.Code != http.StatusBadRequest {
			t.Fatalf("%v answered %d", bad, rec.Code)
		}
	}
	if rec := f.owner(assistantExtensionTabClickPath, url.Values{"tab": {"12"}, "entry": {"2"}}); rec.Code != http.StatusForbidden {
		t.Fatalf("the session clicked: %d", rec.Code)
	}
	call := f.ask(assistantExtensionTabClickPath, url.Values{"tab": {"12"}, "entry": {"2"}})
	cmd := polledCommand(t, polled)
	if cmd.Op != browserextension.OpClick || cmd.Tab != 12 || cmd.Entry != 2 || cmd.Selector != "" || cmd.Owner != f.assistant {
		t.Fatalf("the browser got %+v", cmd)
	}
	result := browserextension.Result{Tab: 12, Element: &browserextension.PageEntry{Kind: "div", Name: "Accept\nall"}, Covered: &browserextension.PageEntry{Kind: "button", Name: "Sign in"}, URL: "https://example.test/home", Title: "Home", Focus: &browserextension.PageEntry{Kind: "<script>", Name: "x"}}
	if rec := controlAnswer(f, control, cmd.ID, result); rec.Code != http.StatusOK {
		t.Fatalf("the answer was refused: %d", rec.Code)
	}
	if got := tabText(t, awaitRecorder(t, call)); got != `Clicked div "Accept all", which lies over button "Sign in" in tab 12. It shows https://example.test/home, titled "Home". The focus is on element "x".` {
		t.Fatalf("the click printed %q", got)
	}

	polled = f.connect(t, control, ownTabs(f))
	call = f.ask(assistantExtensionTabClickPath, url.Values{"tab": {"12"}, "selector": {"form button[type=submit]"}})
	cmd = polledCommand(t, polled)
	if cmd.Entry != 0 || cmd.Selector != "form button[type=submit]" {
		t.Fatalf("the browser got %+v", cmd)
	}
	if rec := controlAnswer(f, control, cmd.ID, browserextension.Result{Error: "No element matches the selector, nothing was done."}); rec.Code != http.StatusOK {
		t.Fatalf("the answer was refused: %d", rec.Code)
	}
	refusedWith(t, awaitRecorder(t, call), http.StatusConflict, "No element matches the selector, nothing was done.")
}

func TestTypedTextGoesToTheBrowserAndNeverComesBack(t *testing.T) {
	f := newBrowserExtensionFixture(t)
	control := f.makeControlToken(t, "Laptop", "7")
	polled := f.connect(t, control, ownTabs(f))
	for _, bad := range []url.Values{
		{"tab": {"12"}, "entry": {"3"}},
		{"tab": {"12"}, "entry": {"3"}, "text": {"a\x00b"}},
		{"tab": {"12"}, "entry": {"3"}, "text": {"a\x1b[2Jb"}},
		{"tab": {"12"}, "entry": {"3"}, "text": {strings.Repeat("ü", maxTabTypeRunes+1)}},
		{"tab": {"12"}, "entry": {"3"}, "text": {"\xff"}},
	} {
		if rec := f.asAssistant(assistantExtensionTabTypePath, bad); rec.Code != http.StatusBadRequest {
			t.Fatalf("%q answered %d", bad.Get("text"), rec.Code)
		}
	}
	secret := "Tr0ub4dor&3\r\nzwei\tdrei 👩‍💻"
	call := f.ask(assistantExtensionTabTypePath, url.Values{"tab": {"12"}, "entry": {"3"}, "text": {secret}, "clear": {"1"}})
	cmd := polledCommand(t, polled)
	if cmd.Op != browserextension.OpType || cmd.Entry != 3 || cmd.Text != "Tr0ub4dor&3\nzwei\tdrei 👩‍💻" || !cmd.Clear {
		t.Fatalf("the browser got %+v", cmd)
	}
	if rec := controlAnswer(f, control, cmd.ID, browserextension.Result{Element: &browserextension.PageEntry{Kind: "password field", Name: "Password"}, Typed: 99, URL: "https://example.test/login", Title: "Log in"}); rec.Code != http.StatusOK {
		t.Fatalf("the answer was refused: %d", rec.Code)
	}
	got := tabText(t, awaitRecorder(t, call))
	if got != `Emptied password field "Password" and typed 25 characters into it in tab 12. It shows https://example.test/login, titled "Log in".` || strings.Contains(got, "Tr0ub4dor") {
		t.Fatalf("the type printed %q", got)
	}

	polled = f.connect(t, control, ownTabs(f))
	call = f.ask(assistantExtensionTabTypePath, url.Values{"tab": {"12"}, "selector": {"#name"}, "clear": {"1"}})
	cmd = polledCommand(t, polled)
	if cmd.Text != "" || !cmd.Clear || cmd.Selector != "#name" {
		t.Fatalf("the browser got %+v", cmd)
	}
	controlAnswer(f, control, cmd.ID, browserextension.Result{Element: &browserextension.PageEntry{Kind: "field", Name: "Name"}, URL: "https://example.test/login"})
	if got := tabText(t, awaitRecorder(t, call)); got != `Emptied field "Name" in tab 12. It shows https://example.test/login.` {
		t.Fatalf("the clear printed %q", got)
	}
}

func TestKeysArePressedByTheirNames(t *testing.T) {
	f := newBrowserExtensionFixture(t)
	control := f.makeControlToken(t, "Laptop", "7")
	polled := f.connect(t, control, ownTabs(f))
	for _, bad := range [][]string{nil, {"Hyper+a"}, {"ab"}, {"Shift+"}, {"\x07"}, make([]string, browserextension.MaxKeys+1)} {
		refusedWith(t, f.asAssistant(assistantExtensionTabPressPath, url.Values{"tab": {"12"}, "key": bad}), http.StatusBadRequest, browserextension.ErrKeys.Error())
	}
	call := f.ask(assistantExtensionTabPressPath, url.Values{"tab": {"12"}, "key": {"ctrl+shift+arrowleft", "Enter", "Meta+a", "space"}})
	cmd := polledCommand(t, polled)
	want := []browserextension.Key{{Key: "ArrowLeft", Shift: true, Ctrl: true}, {Key: "Enter"}, {Key: "a", Meta: true}, {Key: " "}}
	if cmd.Op != browserextension.OpPress || len(cmd.Keys) != len(want) {
		t.Fatalf("the browser got %+v", cmd)
	}
	for i := range want {
		if cmd.Keys[i] != want[i] {
			t.Fatalf("key %d is %+v, want %+v", i, cmd.Keys[i], want[i])
		}
	}
	controlAnswer(f, control, cmd.ID, browserextension.Result{Element: &browserextension.PageEntry{Kind: "page"}, URL: "https://example.test/welcome", Title: "Welcome", Loading: true})
	if got := tabText(t, awaitRecorder(t, call)); got != `Pressed Control+Shift+ArrowLeft, Enter, Meta+a, Space on the page in tab 12. It shows https://example.test/welcome, titled "Welcome", still loading.` {
		t.Fatalf("the press printed %q", got)
	}
}

func TestAPictureLandsInTheWorkspaceOfTheAssistantThatAsked(t *testing.T) {
	f := newBrowserExtensionFixture(t)
	other, err := f.s.assistants.Create("claude")
	if err != nil {
		t.Fatal(err)
	}
	control := f.makeControlToken(t, "Laptop", "7")
	polled := f.connect(t, control, ownTabs(f))
	refusedWith(t, f.asOne(other.ID, assistantExtensionTabScreenshotPath, url.Values{"tab": {"12"}}), http.StatusNotFound, "The browser Laptop has no tab 12 that extension-tab-open opened for you, or it was closed.")
	call := f.ask(assistantExtensionTabScreenshotPath, url.Values{"tab": {"12"}})
	cmd := polledCommand(t, polled)
	if cmd.Op != browserextension.OpScreenshot || cmd.Tab != 12 {
		t.Fatalf("the browser got %+v", cmd)
	}
	picture := pngOf(t, 64, 40)
	if rec := controlPictureAnswer(t, f, control, cmd.ID, browserextension.Result{Tab: 12, URL: "https://example.test/home", Title: "Home"}, picture); rec.Code != http.StatusOK {
		t.Fatalf("the answer was refused: %d %s", rec.Code, rec.Body.String())
	}
	got := tabText(t, awaitRecorder(t, call))
	dir, _ := f.s.workspace.Workdir(f.assistant)
	path := filepath.Join(dir, assistant.FilesDirName, "browser-tab-12.png")
	if got != "Saved a picture of tab 12, 64x40 pixels, at "+path+`. It shows https://example.test/home, titled "Home".` {
		t.Fatalf("the screenshot printed %q", got)
	}
	if saved, err := os.ReadFile(path); err != nil || !bytes.Equal(saved, picture) {
		t.Fatalf("the picture was not saved: %v", err)
	}
	if others, _ := f.s.workspace.Workdir(other.ID); filepath.Dir(path) == filepath.Join(others, assistant.FilesDirName) {
		t.Fatal("the picture landed with the other assistant")
	}

	polled = f.connect(t, control, ownTabs(f))
	call = f.ask(assistantExtensionTabScreenshotPath, url.Values{"tab": {"12"}})
	cmd = polledCommand(t, polled)
	controlPictureAnswer(t, f, control, cmd.ID, browserextension.Result{Tab: 12}, []byte("GIF89a not a png"))
	refusedWith(t, awaitRecorder(t, call), http.StatusConflict, errTabPicture.Error())

	polled = f.connect(t, control, ownTabs(f))
	call = f.ask(assistantExtensionTabScreenshotPath, url.Values{"tab": {"12"}})
	cmd = polledCommand(t, polled)
	controlAnswer(f, control, cmd.ID, browserextension.Result{Tab: 12})
	refusedWith(t, awaitRecorder(t, call), http.StatusConflict, errTabPicture.Error())
}

func TestAPictureOfAGlobalTriggerLandsInItsOwnFolder(t *testing.T) {
	f := newBrowserExtensionFixture(t)
	trigger := addGlobalTrigger(t, f.s, "looks")
	control := f.makeControlToken(t, "Laptop", "7")
	polled := f.connect(t, control, []browserextension.Tab{{ID: 12, URL: "https://example.test/", Owner: trigger.ID}})
	call := make(chan *httptest.ResponseRecorder, 1)
	go func() { call <- f.asOne(trigger.ID, assistantExtensionTabScreenshotPath, url.Values{"tab": {"12"}}) }()
	controlPictureAnswer(t, f, control, polledCommand(t, polled).ID, browserextension.Result{Tab: 12, URL: "https://example.test/"}, pngOf(t, 64, 40))
	path := filepath.Join(f.s.workspace.TriggerDir(trigger.ID), "trigger-files", "browser-tab-12.png")
	if got := tabText(t, awaitRecorder(t, call)); !strings.Contains(got, " at "+path+". ") {
		t.Errorf("the screenshot printed %q", got)
	}
	if _, err := os.Stat(path); err != nil {
		t.Error(err)
	}
}
