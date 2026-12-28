package drafts

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	maxImage  = 10 << 20 // Lark's own limits
	maxVideo  = 30 << 20
	maxFile   = 20 << 20 // mail services take about 25 MB with the encoding
	maxImages = 9
	imageMark = "{{image}}"
	pictureAt = "[Picture %d]" // how people see a mark
	mp4       = "video/mp4"
	imageRef  = "sha256:" // stands where Lark's image key goes until the picture is uploaded
)

// viewable are the kinds the page shows itself. It only offers anything else to download.
var viewable = []string{mp4, "image/png", "image/jpeg", "image/gif", "image/webp"}

// Image is a picture or a video in a draft. The approval covers it through its hash.
type Image struct {
	SHA   string `json:"sha256"`
	Name  string `json:"name,omitempty"` // its file name, only shown
	Video bool   `json:"video,omitempty"`
	Cover string `json:"cover,omitempty"` // of a video: the picture shown until it plays
	File  bool   `json:"file,omitempty"`  // any other file, for an email; the page offers it to download
	Size  int    `json:"size,omitempty"`  // of a file
}

var (
	sha         = regexp.MustCompile(`^[0-9a-f]{64}$`)
	errBigImage = problem(413, "A picture can be at most 10 MB, and a video 30 MB.")
)

func (s *Store) imagePath(sha string) string {
	return filepath.Join(filepath.Dir(s.path), "images", sha)
}

// KeepFile stores any file for an email, and KeepImage a picture or video for a
// draft that will name it. Sweep forgets it if none does.
func (s *Store) KeepFile(raw []byte) (*Image, error) {
	if len(raw) == 0 || len(raw) > maxFile {
		return nil, problem(413, "A file can be at most 20 MB.")
	}
	sum := sha256.Sum256(raw)
	return s.keep(raw, &Image{SHA: hex.EncodeToString(sum[:]), File: true, Size: len(raw)})
}

func (s *Store) KeepImage(raw []byte) (*Image, error) {
	kind := http.DetectContentType(raw)
	if len(raw) > maxVideo || kind != mp4 && len(raw) > maxImage {
		return nil, errBigImage
	}
	if !slices.Contains(viewable, kind) {
		return nil, problem(400, "That is not a PNG, JPEG, GIF or WebP picture, or an MP4 video.")
	}
	sum := sha256.Sum256(raw)
	return s.keep(raw, &Image{SHA: hex.EncodeToString(sum[:]), Video: kind == mp4})
}

func (s *Store) keep(raw []byte, kept *Image) (*Image, error) {
	path := s.imagePath(kept.SHA)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".new-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	if closed := f.Close(); err == nil {
		err = closed
	}
	if err != nil {
		return nil, err
	}
	return kept, os.Rename(f.Name(), path)
}

// image reads a picture and makes sure it is still the one its name says.
func (s *Store) image(name string) (raw []byte, kind string, err error) {
	if !sha.MatchString(name) {
		return nil, "", fmt.Errorf("not a picture: %q", name)
	}
	if raw, err = os.ReadFile(s.imagePath(name)); err != nil {
		return nil, "", err
	}
	if sum := sha256.Sum256(raw); hex.EncodeToString(sum[:]) != name {
		return nil, "", fmt.Errorf("picture %s has changed", name)
	}
	return raw, http.DetectContentType(raw), nil
}

func (s *Store) checkImages(images []Image, files bool) ([]Image, error) {
	if len(images) > maxImages {
		return nil, problem(400, "A message can have at most %d pictures.", maxImages)
	}
	images = slices.Clone(images)
	for i := range images {
		raw, kind, err := s.image(images[i].SHA)
		if err != nil {
			return nil, problem(400, "Picture %d is not here. Upload it again.", i+1)
		}
		if files {
			images[i] = Image{SHA: images[i].SHA, Name: shorten(images[i].Name, 120), File: true, Size: len(raw)}
			continue
		}
		if !slices.Contains(viewable, kind) {
			return nil, problem(400, "Only an email can carry other files than pictures and videos.")
		}
		if images[i].Video = kind == mp4; !images[i].Video {
			images[i].Cover = ""
		} else if _, kind, err := s.image(images[i].Cover); err != nil || kind == mp4 {
			return nil, problem(400, "Video %d has no cover picture.", i+1)
		}
		images[i].Name = shorten(images[i].Name, 120)
	}
	return images, nil
}

func imageRefs(images []Image) (refs []string) {
	for _, i := range images {
		refs = append(refs, imageRef+i.SHA)
	}
	return refs
}

// videoElement is a video in a post.
func videoElement(file, cover string) string {
	return `{"file_key":"` + file + `","image_key":"` + cover + `","tag":"media"}`
}

// asVideos turns the picture elements of videos into video elements.
func asVideos(content string, images []Image) (string, error) {
	for _, i := range images {
		if !i.Video {
			continue
		}
		as := `{"image_key":"` + imageRef + i.SHA + `","tag":"img"}`
		if !strings.Contains(content, as) {
			return "", fmt.Errorf("the video %s has no place in the message", i.Name)
		}
		content = strings.ReplaceAll(content, as, videoElement(imageRef+i.SHA, imageRef+i.Cover))
	}
	return content, nil
}

var picture = regexp.MustCompile(`\[Picture (\d+)\]`)

// byName writes each {{image}} as people see it: [Picture 1], [Picture 2].
func byName(text string) string {
	for n := 1; strings.Contains(text, imageMark); n++ {
		text = strings.Replace(text, imageMark, fmt.Sprintf(pictureAt, n), 1)
	}
	return text
}

// fromNames undoes byName after an edit. Moving [Picture 2] moves that picture,
// and taking it out drops it. A number no picture has is just text.
func fromNames(text string, images []Image) (string, []Image) {
	var kept []Image
	seen := map[int]bool{}
	text = picture.ReplaceAllStringFunc(text, func(m string) string {
		n, _ := strconv.Atoi(picture.FindStringSubmatch(m)[1])
		if n < 1 || n > len(images) || seen[n] {
			return m
		}
		seen[n] = true
		kept = append(kept, images[n-1])
		return imageMark
	})
	return text, kept
}

// withMarks puts pictures the text does not place at its end.
func withMarks(text string, images int) string {
	for n := strings.Count(text, imageMark); n < images; n++ {
		text += "\n" + imageMark
	}
	return text
}

// avatar keeps a picture of who a draft goes to: the one other person in the
// chat, or the chat. It only helps to tell messages apart, so it may be missing.
func (s *Store) avatar(d *Draft, place Place, names map[string]string) string {
	chat, person := d.Payload.ChatID, d.Person
	if person == "" {
		if targets := d.recipients(); len(targets) == 1 {
			person = targets[0]
		}
	}
	if person == "" && len(names) == 2 && names[s.cfg.OwnerID] != "" {
		for id := range names {
			if id != s.cfg.OwnerID {
				person = id
			}
		}
	}
	if place.Direct {
		person = s.cfg.OwnerID
	}
	if chat == "" && person == "" {
		return ""
	}
	raw, err := s.lark.Avatar(chat, person)
	if err != nil {
		return ""
	}
	kept, err := s.KeepImage(raw)
	if err != nil {
		return ""
	}
	return kept.SHA
}

// sweepImages deletes pictures the page does not show any more. A new one gets an hour
// to be named by a draft.
func (s *Store) sweepImages() {
	used := map[string]bool{}
	for _, d := range s.data.Drafts {
		if d.Decided.IsZero() || s.now().Sub(d.Decided) < Lifetime { // the page still lists it
			used[d.To.Avatar] = true
			for _, i := range d.Images {
				used[i.SHA], used[i.Cover] = true, true
			}
		}
	}
	files, _ := os.ReadDir(filepath.Dir(s.imagePath("x")))
	for _, f := range files {
		if info, err := f.Info(); err == nil && !used[f.Name()] && s.now().Sub(info.ModTime()) > time.Hour {
			if err := os.Remove(s.imagePath(f.Name())); err != nil {
				log.Printf("a picture stays: %v", err)
			}
		}
	}
}

// destination says where a draft goes, as Lark describes it now. A draft for
// one or more people goes to the private group with them, which may not exist yet.
func (s *Store) destination(d *Draft) (Place, map[string]string, error) {
	if targets := d.recipients(); len(targets) > 0 {
		if s.cfg.OwnerID == "" || s.cfg.OwnerName == "" {
			return Place{}, nil, problem(400, "This service is not set up for private groups. Give a chat id (oc_…).")
		}
		if len(targets) == 1 && targets[0] == s.cfg.OwnerID {
			return Place{}, nil, problem(400, "For the owner, use 'me'.")
		}
		if d.Payload.ParentID != "" {
			return Place{}, nil, problem(400, "To reply to a message, give its chat id (oc_…).")
		}
		names := map[string]string{s.cfg.OwnerID: s.cfg.OwnerName}
		var peopleNames []string
		for _, id := range targets {
			if id == s.cfg.OwnerID {
				return Place{}, nil, problem(400, "Do not include the owner in the list; they are added automatically.")
			}
			name, err := s.lark.Person(id)
			if err != nil {
				if len(targets) == 1 {
					return Place{}, nil, problem(400, "Lark does not say who that person is: %v", err)
				}
				return Place{}, nil, problem(400, "Lark does not say who %s is: %v", id, err)
			}
			names[id] = name
			peopleNames = append(peopleNames, name)
		}
		group := Group{
			Name:   strings.Join(peopleNames, ", ") + " & " + s.cfg.OwnerName,
			People: append([]string{s.cfg.OwnerID}, targets...),
		}
		var err error
		d.Payload.ChatID, err = s.privateGroup(group)
		if err != nil {
			return Place{}, nil, problem(502, "Lark could not be asked for the private group: %v", err)
		}
		d.Payload.Members = nil
		if d.Payload.ChatID == "" {
			d.Payload.Group = &group
			return Place{
					ID:      groupCacheKey(targets),
					Name:    group.Name,
					Members: len(group.People),
					People:  append(peopleNames, s.cfg.OwnerName),
					New:     true,
				},
				names, nil
		}
		d.Payload.Group, d.Payload.Members = nil, group.People
	}
	place, names, err := s.place(d.Payload.ChatID)
	if err != nil {
		return place, nil, problem(400, "%s cannot open that chat: %v", s.cfg.SenderName, err)
	}
	return place, names, nil
}

// privateGroup finds a chat with this name and nobody else in it.
func (s *Store) privateGroup(g Group) (string, error) {
	fits := func(id string) (bool, error) {
		place, names, err := s.lark.Place(id)
		if err != nil || place.Direct || place.Name != g.Name || place.Members != len(g.People) || len(names) != len(g.People) {
			return false, err
		}
		for _, id := range g.People {
			if names[id] == "" {
				return false, nil
			}
		}
		return true, nil
	}
	s.mu.Lock()
	made := s.data.Groups[groupCacheKey(g.People[1:])] // Lark's search may not know a new group yet
	s.mu.Unlock()
	if made != "" {
		if ok, err := fits(made); ok && err == nil {
			return made, nil
		}
	}
	found, err := s.lark.Groups(g.Name)
	if err != nil {
		return "", err
	}
	for _, id := range found {
		if ok, err := fits(id); ok || err != nil {
			return id, err
		}
	}
	return "", nil
}

// readers are the only people who may be in the group a draft goes to; none when it was
// addressed to a chat, or to a group that is still to be made. A draft from before
// Payload.Members existed names them by who it was written to.
func (s *Store) readers(d *Draft) []string {
	if to := d.recipients(); len(d.Payload.Members) == 0 && d.Payload.Group == nil && d.Payload.Outside == nil && len(to) > 0 {
		return append([]string{s.cfg.OwnerID}, to...)
	}
	return d.Payload.Members
}

func onlyThese(names map[string]string, people []string) bool {
	return len(names) == len(people) && !slices.ContainsFunc(people, func(id string) bool { return names[id] == "" })
}

// deliver does what was approved: uploads the pictures, makes the group if it is
// still missing, and posts the message. Before the post, any error means that
// nothing was sent.
func (s *Store) deliver(d *Draft) (chat string, sent SentMessage, err error) {
	p := d.Payload
	for _, i := range d.Images {
		if _, _, err := s.image(i.SHA); err != nil {
			return "", sent, err
		}
		if i.Video {
			if _, _, err := s.image(i.Cover); err != nil {
				return "", sent, err
			}
			cover, err := s.lark.Upload(s.imagePath(i.Cover))
			if err != nil {
				return "", sent, fmt.Errorf("the cover of a video could not be uploaded: %v", err)
			}
			key, err := s.lark.UploadVideo(s.imagePath(i.SHA))
			if err != nil {
				return "", sent, fmt.Errorf("a video could not be uploaded: %v", err)
			}
			p.Content = strings.ReplaceAll(p.Content, videoElement(imageRef+i.SHA, imageRef+i.Cover), videoElement(key, cover))
			continue
		}
		key, err := s.lark.Upload(s.imagePath(i.SHA))
		if err != nil {
			return "", sent, fmt.Errorf("a picture could not be uploaded: %v", err)
		}
		p.Content = strings.ReplaceAll(p.Content, `"image_key":"`+imageRef+i.SHA+`"`, `"image_key":"`+key+`"`)
	}
	if p.Group != nil {
		if p.ChatID, err = s.privateGroup(*p.Group); err == nil && p.ChatID == "" {
			p.ChatID, err = s.lark.CreateGroup(*p.Group, d.ID)
		}
		if err != nil {
			return "", sent, fmt.Errorf("the private group could not be created: %v", err)
		}
	}
	if only := s.readers(d); len(only) > 0 { // he approved these readers and nobody else
		_, names, err := s.lark.Place(p.ChatID)
		if err != nil {
			return "", sent, fmt.Errorf("who is in the group could not be checked: %v", err)
		}
		if !onlyThese(names, only) {
			return "", sent, errors.New("the people in the group are not the ones you approved any more")
		}
	}
	sent, err = s.lark.Send(p, d.ID)
	return p.ChatID, sent, err
}
