package slack

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/marein/dev-cockpit/internal/markdown"
)

// maxFiles is how many files of a member's message reach an assistant and
// how many files of an answer reach Slack, what one message of Slack holds.
const maxFiles = 10

// maxLinks bounds the links of one answer that are looked at for a file.
const maxLinks = 100

// maxShareBytes bounds a file an answer sends to Slack.
const maxShareBytes = 100 << 20

// slackFile is a file of a message as Slack describes it.
type slackFile struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Title    string `json:"title"`
	Mode     string `json:"mode"`
	Size     int64  `json:"size"`
	Download string `json:"url_private_download"`
	Access   string `json:"file_access"`
}

func (f slackFile) label() string {
	for _, n := range []string{f.Name, f.Title} {
		if n = oneLine(n, 200); n != "" {
			return n
		}
	}
	return ""
}

// fetch stores the files of a member's message for an assistant and answers
// the names it stored them by, beside one sentence for every file that did
// not come along.
func (r *session) fetch(assistant string, files []slackFile) (names, refused []string) {
	for i, f := range files {
		if i == maxFiles {
			refused = append(refused, fmt.Sprintf("%d more files were not sent to the assistant. One message takes %d.", len(files)-maxFiles, maxFiles))
			break
		}
		stored, err := r.fetchOne(assistant, f)
		if err != nil {
			label := f.label()
			if label == "" {
				label = "A file"
			}
			refused = append(refused, label+" was not sent to the assistant. "+err.Error())
			log.Printf("slack: a file of a member did not reach the assistant %s: %v", assistant, err)
			continue
		}
		names = append(names, stored)
	}
	return names, refused
}

func (r *session) fetchOne(assistant string, f slackFile) (string, error) {
	if (f.Download == "" || f.Access == "check_file_info") && slackID(f.ID) {
		var info struct {
			File slackFile `json:"file"`
		}
		if err := r.api.call(r.ctx, "files.info", r.tokens.Bot, url.Values{"file": {f.ID}}, &info); err != nil {
			return "", err
		}
		f = info.File
	}
	if f.Download == "" || f.label() == "" || f.Mode == "external" || f.Mode == "tombstone" || f.Mode == "hidden_by_limit" {
		return "", errors.New("Slack offers no download of it.")
	}
	body, err := r.api.download(r.ctx, f.Download, r.tokens.Bot)
	if err != nil {
		return "", err
	}
	defer body.Close()
	return r.svc.apps.Attach(assistant, f.label(), f.Size, body)
}

// sharable are the files an answer links inside its assistant's workspace,
// each once, by their real path. A link that leads anywhere else names none.
func (r *session) sharable(assistant string, m Message) []string {
	if m.Kind != KindAnswer {
		return nil
	}
	var paths []string
	for i, link := range markdown.LinkTargets(m.Text) {
		if i == maxLinks || len(paths) == maxFiles {
			break
		}
		if path, err := r.svc.apps.File(assistant, link); err == nil && !slices.Contains(paths, path) {
			paths = append(paths, path)
		}
	}
	return paths
}

// errSkip is a file that does not go: gone since, empty or too large.
var errSkip = errors.New("skipped")

// share sends files into a thread as one message of the bot. Slack shows a
// picture in it. A file that does not go is passed over.
func (r *session) share(t tie, paths []string) error {
	var done []map[string]string
	for _, path := range paths {
		id, err := r.shareOne(path)
		if errors.Is(err, errSkip) {
			log.Printf("slack: a file of the assistant %s is gone, empty or too large and stays behind", t.Assistant)
			continue
		}
		if err != nil {
			return err
		}
		done = append(done, map[string]string{"id": id, "title": filepath.Base(path)})
	}
	if len(done) == 0 {
		return nil
	}
	encoded, _ := json.Marshal(done)
	return r.api.call(r.ctx, "files.completeUploadExternal", r.tokens.Bot, url.Values{"files": {string(encoded)}, "channel_id": {t.Channel}, "thread_ts": {t.Thread}}, nil)
}

func (r *session) shareOne(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", errSkip
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > maxShareBytes {
		return "", errSkip
	}
	var slot struct {
		URL string `json:"upload_url"`
		ID  string `json:"file_id"`
	}
	fields := url.Values{"filename": {filepath.Base(path)}, "length": {strconv.FormatInt(info.Size(), 10)}}
	if err := r.api.call(r.ctx, "files.getUploadURLExternal", r.tokens.Bot, fields, &slot); err != nil {
		return "", err
	}
	if !slackID(slot.ID) {
		return "", &apiError{code: "an upload without a file"}
	}
	return slot.ID, r.api.upload(r.ctx, slot.URL, file, info.Size())
}
