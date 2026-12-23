package assistant

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/marein/dev-cockpit/internal/filesystem"
)

// linkUploadDirName is the folder inside an instance's directory that holds
// what guests attached and did not send yet, a folder per shared link. It lies
// beside the workspace on purpose: no message can link a file in it and no
// turn finds one, so an unsent file is nobody's to open. A send moves its files
// to the other uploads.
const linkUploadDirName = "link-upload"

// LinkUploadDir is where the files of an instance's guests wait for their
// message, for the shared link of that id.
func (s *Service) LinkUploadDir(link, id string) (string, error) {
	if !ValidID(id) || !ValidID(link) {
		return "", errors.New("Invalid assistant.")
	}
	return filepath.Join(s.store.InstanceDir(id), linkUploadDirName, link), nil
}

// SendFromLink is SendFrom for the guest of a link. files names what they
// uploaded through that link, any other name is refused. A refused message
// leaves its files waiting for the next try.
func (s *Service) SendFromLink(id, prompt string, files []string, quotes []MessageQuote, from *From) (Run, error) {
	waiting, attachments, err := s.takeLinkUploads(from.Link, id, files)
	if err != nil {
		return Run{}, err
	}
	run, err := s.SendFrom(id, prompt, attachments, quotes, from)
	if err != nil {
		for _, a := range attachments {
			removeUpload(a.Path)
		}
		return Run{}, err
	}
	for _, path := range waiting {
		removeUpload(path)
	}
	return run, nil
}

// takeLinkUploads puts the waiting files of a link beside the instance's other
// uploads as well. It answers where they waited and what the message carries.
func (s *Service) takeLinkUploads(link, id string, names []string) (waiting []string, taken []Attachment, err error) {
	if len(names) == 0 {
		return nil, nil, nil
	}
	defer func() {
		if err == nil {
			return
		}
		for _, a := range taken {
			removeUpload(a.Path)
		}
		waiting, taken = nil, nil
	}()
	from, err := s.LinkUploadDir(link, id)
	if err != nil {
		return nil, nil, err
	}
	to, err := s.store.UploadDir(id)
	if err != nil {
		return nil, nil, err
	}
	for _, name := range names {
		file, err := filesystem.OpenFile(from, name)
		if err != nil {
			return waiting, taken, fmt.Errorf("%s is no longer available. Remove it or attach it again.", truncateRunes(oneLine(name), MaxTitleRunes))
		}
		_ = file.Close()
		if slices.Contains(waiting, file.Path) {
			continue
		}
		placed, err := filesystem.LinkFile(file.Path, to)
		if err != nil {
			return waiting, taken, err
		}
		waiting = append(waiting, file.Path)
		taken = append(taken, Attachment{Name: placed.Name, Path: placed.Path, Media: MediaKind(placed.Name), Size: placed.Size})
	}
	return waiting, taken, nil
}

func removeUpload(path string) {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("assistant: remove an upload: %v", err)
	}
}

// reapLinkUploads drops the files of one instance's guests that waited past
// cutoff, and the folders of links that hold none. Only the guest's browser
// knows a waiting file, so its age alone decides.
func (s *Service) reapLinkUploads(id string, cutoff time.Time) int {
	root := filepath.Join(s.store.InstanceDir(id), linkUploadDirName)
	links, err := os.ReadDir(root)
	if err != nil {
		return 0
	}
	old := func(entry os.DirEntry) bool {
		info, err := entry.Info()
		return err == nil && !info.ModTime().After(cutoff)
	}
	removed := 0
	for _, link := range links {
		dir := filepath.Join(root, link.Name())
		empty := old(link)
		files, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, file := range files {
			if old(file) && os.Remove(filepath.Join(dir, file.Name())) == nil {
				removed++
			} else {
				empty = false
			}
		}
		if empty {
			_ = os.Remove(dir)
		}
	}
	return removed
}
