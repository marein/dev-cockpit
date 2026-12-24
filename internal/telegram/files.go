package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime/multipart"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/marein/dev-cockpit/internal/chatbot"
)

const (
	// maxFetch is the largest file Telegram hands a bot, maxShare the
	// largest a bot sends, maxPhoto the largest it sends as a photo.
	maxFetch = 20 << 20
	maxShare = 50 << 20
	maxPhoto = 10 << 20
	// hearWait bounds the transcript of a voice message, the engine's cold
	// start included. The engine keeps warming after it.
	hearWait = 2 * time.Minute
)

var errTooLarge = errors.New("Telegram hands a bot files up to 20 MB.")

// tgFile is a file of a message as the Bot API describes it.
type tgFile struct {
	ID     string `json:"file_id"`
	Unique string `json:"file_unique_id"`
	Size   int64  `json:"file_size"`
	Name   string `json:"file_name"`
}

// The kinds of file a message carries, each named the way the stored file
// is named where Telegram gives it no name.
const (
	kindDocument  = "document"
	kindPhoto     = "photo"
	kindAudio     = "audio"
	kindVideo     = "video"
	kindVoice     = "voice-message"
	kindVideoNote = "video-message"
	kindAnimation = "animation"
	kindSticker   = "sticker"
)

var kindWords = map[string]string{
	kindDocument:  "A file",
	kindPhoto:     "A photo",
	kindAudio:     "An audio file",
	kindVideo:     "A video",
	kindVoice:     "The voice message",
	kindVideoNote: "A video message",
	kindAnimation: "An animation",
	kindSticker:   "A sticker",
}

// incoming is a file of a member's message: what Telegram calls it, the
// name it came with and, once read, its path at Telegram and its bytes.
type incoming struct {
	file tgFile
	kind string
	name string
	path string
	data []byte
}

// attachment is the file a message carries, a photo in its largest size.
func (m *message) attachment() (incoming, bool) {
	var f *tgFile
	kind := ""
	switch {
	case m.Document != nil:
		f, kind = m.Document, kindDocument
	case len(m.Photo) > 0:
		f, kind = &m.Photo[len(m.Photo)-1], kindPhoto
	case m.Audio != nil:
		f, kind = m.Audio, kindAudio
	case m.Video != nil:
		f, kind = m.Video, kindVideo
	case m.Voice != nil:
		f, kind = m.Voice, kindVoice
	case m.VideoNote != nil:
		f, kind = m.VideoNote, kindVideoNote
	case m.Animation != nil:
		f, kind = m.Animation, kindAnimation
	case m.Sticker != nil:
		f, kind = m.Sticker, kindSticker
	}
	if f == nil || f.ID == "" || len(f.ID) > 256 {
		return incoming{}, false
	}
	return incoming{file: *f, kind: kind, name: chatbot.OneLine(f.Name, 200)}, true
}

// label is how a line about a file names it.
func (f incoming) label() string {
	if f.name != "" {
		return f.name
	}
	return kindWords[f.kind]
}

// extension is the ending of a path Telegram named, where it is a plain one.
var extension = regexp.MustCompile(`^\.[A-Za-z0-9]{1,8}$`)

// stored is the name a file is stored as: the one it came with, else its
// kind with the ending of its path at Telegram.
func (f incoming) stored() string {
	if f.name != "" {
		return f.name
	}
	if ext := filepath.Ext(f.path); extension.MatchString(ext) {
		return f.kind + strings.ToLower(ext)
	}
	return f.kind
}

// read fetches the bytes of a file from Telegram, within maxFetch.
func (r *session) read(f *incoming) error {
	if f.data != nil {
		return nil
	}
	if f.file.Size > maxFetch {
		return errTooLarge
	}
	var got struct {
		Path string `json:"file_path"`
		Size int64  `json:"file_size"`
	}
	err := r.api.call(r.ctx, "getFile", map[string]any{"file_id": f.file.ID}, &got)
	switch {
	case says(err, "file is too big"), err == nil && got.Size > maxFetch:
		return errTooLarge
	case err != nil:
		return err
	}
	data, err := r.api.fetch(r.ctx, got.Path, maxFetch)
	if err != nil {
		return err
	}
	f.path, f.data = got.Path, data
	return nil
}

// fetch stores the files of a member's message for an assistant, with one
// sentence for each that did not come along.
func (r *session) fetch(assistant string, files []incoming) (names, refused []string) {
	for i := range files {
		f := &files[i]
		name, err := r.fetchOne(assistant, f)
		if err != nil {
			refused = append(refused, f.label()+" was not sent to the assistant. "+err.Error())
			log.Printf("telegram: a file of a member did not reach the assistant %s: %v", assistant, err)
			continue
		}
		names = append(names, name)
	}
	return names, refused
}

func (r *session) fetchOne(assistant string, f *incoming) (string, error) {
	if err := r.read(f); err != nil {
		return "", err
	}
	return r.svc.apps.Attach(assistant, f.stored(), int64(len(f.data)), bytes.NewReader(f.data))
}

// hear turns a voice message into words with the cockpit's speech to text.
// Where the cockpit cannot, the clip goes to the assistant as a file and why
// is the line that says so. An error is a clip that could not be read.
func (r *session) hear(f *incoming) (words, why string, err error) {
	if err := r.read(f); err != nil {
		return "", "", err
	}
	ctx, cancel := context.WithTimeout(r.ctx, hearWait)
	defer cancel()
	words, err = r.svc.apps.Hear(ctx, f.data)
	if err != nil {
		return "", "Voice message as a file. " + err.Error(), nil
	}
	return words, "", nil
}

// Share sends files into a tie's topic as one message of the bot: photos
// where all of them are, else documents. A file above what Telegram takes
// from a bot is named in its caption, behind are those gone or empty.
func (r *session) Share(t chatbot.Tie, paths []string) (behind []string, err error) {
	var going, large []string
	photos := true
	for _, path := range paths {
		info, err := os.Stat(path)
		switch {
		case err != nil || !info.Mode().IsRegular() || info.Size() == 0:
			log.Printf("telegram: a file of the assistant %s is gone or empty and stays behind", t.Assistant)
			behind = append(behind, path)
			continue
		case info.Size() > maxShare:
			large = append(large, filepath.Base(path))
			continue
		}
		going = append(going, path)
		photos = photos && info.Size() <= maxPhoto && photo(path)
	}
	caption := ""
	if len(large) > 0 {
		caption = "<i>" + esc(chatbot.Cut("Larger than the 50 MB Telegram takes from a bot, so only in the cockpit: "+strings.Join(large, ", "), 1000)) + "</i>"
	}
	if len(going) == 0 {
		if caption != "" {
			_, err = r.send(t.Channel, t.Thread, caption, nil)
		}
		return behind, err
	}
	err = r.shareAs(t, going, photos, caption)
	if e := refusal(err); photos && e != nil && e.code == 400 && !gone(err) {
		err = r.shareAs(t, going, false, caption)
	}
	return behind, err
}

// photo says a file shows as a photo in Telegram.
func photo(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg", ".png", ".webp":
		return true
	}
	return false
}

// shareAs sends files as photos or documents, one alone, several as an
// album, the caption under it.
func (r *session) shareAs(t chatbot.Tie, paths []string, photos bool, caption string) error {
	kind, method := "document", "sendDocument"
	if photos {
		kind, method = "photo", "sendPhoto"
	}
	if len(paths) > 1 {
		method = "sendMediaGroup"
	}
	form := func(mw *multipart.Writer) error {
		fields := map[string]string{"chat_id": t.Channel}
		if t.Thread != "" {
			fields["message_thread_id"] = t.Thread
		}
		if len(paths) == 1 && caption != "" {
			fields["caption"], fields["parse_mode"] = caption, "HTML"
		}
		if len(paths) > 1 {
			media := make([]map[string]string, len(paths))
			for i := range paths {
				media[i] = map[string]string{"type": kind, "media": "attach://f" + strconv.Itoa(i)}
			}
			if caption != "" {
				media[0]["caption"], media[0]["parse_mode"] = caption, "HTML"
			}
			encoded, _ := json.Marshal(media)
			fields["media"] = string(encoded)
		}
		for name, value := range fields {
			if err := mw.WriteField(name, value); err != nil {
				return err
			}
		}
		for i, path := range paths {
			name := kind
			if len(paths) > 1 {
				name = "f" + strconv.Itoa(i)
			}
			if err := attach(mw, name, path); err != nil {
				return err
			}
		}
		return nil
	}
	return r.api.upload(r.ctx, method, form, nil)
}

// attach writes one file into a form, at most maxShare of it.
func attach(mw *multipart.Writer, field, path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	part, err := mw.CreateFormFile(field, filepath.Base(path))
	if err != nil {
		return err
	}
	_, err = io.Copy(part, io.LimitReader(file, maxShare))
	return err
}
