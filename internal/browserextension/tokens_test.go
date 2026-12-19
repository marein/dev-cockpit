package browserextension

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCreateStoresOnlyTheHash(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	created, token, err := s.Create("  Laptop  ")
	if err != nil {
		t.Fatal(err)
	}
	if created.Name != "Laptop" || created.ID == "" || !created.UsedAt.IsZero() {
		t.Fatalf("created %+v", created)
	}
	data, err := os.ReadFile(filepath.Join(dir, "browser-extension", "tokens.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), token) {
		t.Fatal("the token stands in the file")
	}
	info, err := os.Stat(filepath.Join(dir, "browser-extension", "tokens.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the file is %v, %v", info.Mode().Perm(), err)
	}
	got, err := s.Lookup(token, KindSend)
	if err != nil || got.ID != created.ID || got.Name != "Laptop" {
		t.Fatalf("lookup %+v %v", got, err)
	}
}

func TestLookupRefusesWhatOpensNothing(t *testing.T) {
	s := NewStore(t.TempDir())
	_, token, err := s.Create("Laptop")
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "x", token + "A", strings.ToUpper(token), strings.Repeat("A", 43)} {
		if _, err := s.Lookup(bad, KindSend); err != ErrNotFound {
			t.Fatalf("lookup %q: %v", bad, err)
		}
	}
}

func TestRevokeEndsTheTokenAtOnce(t *testing.T) {
	s := NewStore(t.TempDir())
	created, token, err := s.Create("Laptop")
	if err != nil {
		t.Fatal(err)
	}
	other, otherToken, err := s.Create("Desktop")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Revoke(created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Lookup(token, KindSend); err != ErrNotFound {
		t.Fatalf("a revoked token still opens: %v", err)
	}
	if got, err := s.Lookup(otherToken, KindSend); err != nil || got.ID != other.ID {
		t.Fatalf("the other token: %+v %v", got, err)
	}
	if err := s.Revoke(created.ID); err != ErrNotFound {
		t.Fatalf("revoking twice: %v", err)
	}
}

func TestLastUseIsWrittenAtMostOnceAMinute(t *testing.T) {
	s := NewStore(t.TempDir())
	now := time.Date(2026, 11, 12, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	_, token, err := s.Create("Laptop")
	if err != nil {
		t.Fatal(err)
	}
	if !s.List()[0].UsedAt.IsZero() {
		t.Fatal("a new token reads as used")
	}
	if _, err := s.Lookup(token, KindSend); err != nil {
		t.Fatal(err)
	}
	if got := s.List()[0].UsedAt; !got.Equal(now) {
		t.Fatalf("used at %v", got)
	}
	first := now
	now = now.Add(30 * time.Second)
	if _, err := s.Lookup(token, KindSend); err != nil {
		t.Fatal(err)
	}
	if got := s.List()[0].UsedAt; !got.Equal(first) {
		t.Fatalf("written again within the minute: %v", got)
	}
	now = now.Add(31 * time.Second)
	if _, err := s.Lookup(token, KindSend); err != nil {
		t.Fatal(err)
	}
	if got := s.List()[0].UsedAt; !got.Equal(now) {
		t.Fatalf("not written after the minute: %v", got)
	}
}

func TestCreateBoundsNameAndCount(t *testing.T) {
	s := NewStore(t.TempDir())
	for _, bad := range []string{"", "   ", "two\nlines", "tab\there", strings.Repeat("x", MaxNameLength+1)} {
		if _, _, err := s.Create(bad); err == nil {
			t.Fatalf("the name %q was taken", bad)
		}
	}
	if _, _, err := s.Create(strings.Repeat("ü", MaxNameLength)); err != nil {
		t.Fatalf("a name of %d runes: %v", MaxNameLength, err)
	}
	if _, _, err := s.Create(strings.Repeat("Ü", MaxNameLength)); err == nil {
		t.Fatal("a name taken in another case was made again")
	}
	for i := len(s.List()); i < MaxTokens; i++ {
		if _, _, err := s.Create("Browser " + string(rune('a'+i))); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := s.Create("One more"); err == nil || !strings.Contains(err.Error(), "Revoke one") {
		t.Fatalf("a token past the bound: %v", err)
	}
}

func TestAnUnreadableFileOpensNothing(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	_, token, err := s.Create("Laptop")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "browser-extension", "tokens.json")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Lookup(token, KindSend); err != ErrNotFound {
		t.Fatalf("an unreadable file opened the token: %v", err)
	}
	if _, _, err := s.Create("Desktop"); err == nil {
		t.Fatal("a create over an unreadable file went through")
	}
}

func TestAControlTokenOpensControlUntilItExpires(t *testing.T) {
	s := NewStore(t.TempDir())
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	for _, days := range []int{0, -1, MaxControlDays + 1} {
		if _, _, err := s.CreateControl("Laptop", days); err == nil {
			t.Fatalf("a control token for %d days was made", days)
		}
	}
	created, token, err := s.CreateControl("Laptop", 7)
	if err != nil || created.Kind != KindControl || !created.ExpiresAt.Equal(now.AddDate(0, 0, 7)) {
		t.Fatalf("created %+v %v", created, err)
	}
	sent, sendToken, err := s.Create("Laptop")
	if err != nil || sent.KindOf() != KindSend {
		t.Fatalf("a send token named like a control token: %+v %v", sent, err)
	}
	if _, _, err := s.CreateControl("laptop", 1); err == nil {
		t.Fatal("two control tokens share a name")
	}
	if _, err := s.Lookup(token, KindSend); err != ErrOtherKind {
		t.Fatalf("a control token sends: %v", err)
	}
	if _, err := s.Lookup(sendToken, KindControl); err != ErrOtherKind {
		t.Fatalf("a send token controls: %v", err)
	}
	if got, err := s.Lookup(token, KindControl); err != nil || got.ID != created.ID {
		t.Fatalf("the control token: %+v %v", got, err)
	}
	if got, err := s.Control(created.ID); err != nil || got.Name != "Laptop" {
		t.Fatalf("the control token by id: %+v %v", got, err)
	}
	if _, err := s.Control(sent.ID); err != ErrNotFound {
		t.Fatalf("a send token reads as control: %v", err)
	}
	now = created.ExpiresAt
	if _, err := s.Lookup(token, KindControl); err != ErrExpired {
		t.Fatalf("an expired control token: %v", err)
	}
	if _, err := s.Control(created.ID); err != ErrExpired {
		t.Fatalf("an expired control token by id: %v", err)
	}
	if _, err := s.Lookup(sendToken, KindSend); err != nil {
		t.Fatalf("a send token expired with it: %v", err)
	}
	if err := s.Revoke(created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Control(created.ID); err != ErrNotFound {
		t.Fatalf("a revoked control token by id: %v", err)
	}
}

func TestHasControlWhileAControlTokenOpens(t *testing.T) {
	s := NewStore(t.TempDir())
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	if s.HasControl() {
		t.Fatal("control without a token")
	}
	if _, _, err := s.Create("Laptop"); err != nil {
		t.Fatal(err)
	}
	if s.HasControl() {
		t.Fatal("a send token counts as control")
	}
	short, _, err := s.CreateControl("Laptop", 1)
	if err != nil {
		t.Fatal(err)
	}
	long, _, err := s.CreateControl("Desktop", 7)
	if err != nil {
		t.Fatal(err)
	}
	if !s.HasControl() {
		t.Fatal("no control with two control tokens")
	}
	now = short.ExpiresAt
	if !s.HasControl() {
		t.Fatal("no control while one token still holds")
	}
	if err := s.Revoke(long.ID); err != nil {
		t.Fatal(err)
	}
	if s.HasControl() {
		t.Fatal("control with the last token revoked and the other expired")
	}
	if _, _, err := s.CreateControl("Tablet", 1); err != nil {
		t.Fatal(err)
	}
	if !s.HasControl() {
		t.Fatal("no control with a fresh token")
	}
	now = now.AddDate(0, 0, 1)
	if s.HasControl() {
		t.Fatal("control with every token expired")
	}
}

// Tokens of master carry no kind and no expiry, tokens of a later build may
// carry a kind this one does not know.
func TestTokensOfOtherBuildsRead(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	_, sendToken, err := s.Create("Laptop")
	if err != nil {
		t.Fatal(err)
	}
	_, controlToken, err := s.CreateControl("Laptop", 3)
	if err != nil {
		t.Fatal(err)
	}
	_, laterToken, err := s.Create("Tablet")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "browser-extension", "tokens.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var stored map[string][]map[string]any
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatal(err)
	}
	if _, has := stored["tokens"][0]["kind"]; has {
		t.Fatalf("a send token is written with a kind: %s", data)
	}
	if _, has := stored["tokens"][0]["expiresAt"]; has {
		t.Fatalf("a send token is written with an expiry: %s", data)
	}
	if hash, _ := stored["tokens"][1]["hash"].(string); hash != "" || stored["tokens"][1]["controlHash"] == nil {
		t.Fatalf("a control token is written with a hash a build before control reads: %s", data)
	}
	stored["tokens"][2]["kind"] = "later"
	data, _ = json.Marshal(stored)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Lookup(sendToken, KindSend); err != nil || got.Name != "Laptop" {
		t.Fatalf("a token of master: %+v %v", got, err)
	}
	if got, err := s.Lookup(controlToken, KindControl); err != nil || got.ExpiresAt.IsZero() {
		t.Fatalf("a control token: %+v %v", got, err)
	}
	for _, kind := range []string{KindSend, KindControl} {
		if _, err := s.Lookup(laterToken, kind); err != ErrNotFound {
			t.Fatalf("a token of an unknown kind opens %s: %v", kind, err)
		}
	}
	if len(s.List()) != 3 {
		t.Fatalf("the list lost a token: %+v", s.List())
	}
}
